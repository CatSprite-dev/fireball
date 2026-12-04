package load

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// candlesSource — источник свечей в таблице sync_state.
const candlesSource = "candles"

// candleRequest — какие свечи докачать: инструмент uid с дня From по сегодня.
type candleRequest struct {
	UID  string
	From time.Time
}

// candleRequests — с какого дня докачивать свечи инструментов uids. Уже скачанный — за день
// до synced_to: сам synced_to скачивается заново (свеча того дня могла быть незакрытой), а лишний
// день — запас на случай, если метка времени свечи раньше начала дня. Ещё не скачанный — с start.
func candleRequests(uids []string, start time.Time, syncedTo map[string]time.Time) []candleRequest {
	requests := make([]candleRequest, 0, len(uids))
	for _, uid := range uids {
		from := start
		if day, ok := syncedTo[uid]; ok {
			from = day.AddDate(0, 0, -1)
		}
		requests = append(requests, candleRequest{UID: uid, From: from})
	}
	return requests
}

// syncCandles докачивает дневные свечи всех нужных расчёту инструментов (book.candleUIDs) с первой
// операции минус historyLead дней, а инструментов и валют из целей вне книги (book.targetCandleUIDs) —
// за targetHistory дней, если они ещё не качались.
func (l *Loader) syncCandles(ctx context.Context) error {
	b, err := l.readBook(ctx)
	if err != nil {
		return err
	}
	syncedTo, err := l.candlesSyncedTo(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	return l.downloadCandles(ctx, b.candlePlan(l.base, syncedTo, now), now)
}

// candlePlan — какие свечи докачать: инструменты книги с первой операции минус historyLead дней,
// инструменты и валюты целей вне книги — с recentStart. Уже скачанные — от synced_to (candleRequests).
func (b *book) candlePlan(base string, syncedTo map[string]time.Time, now time.Time) []candleRequest {
	var requests []candleRequest
	if first := ledger.FirstDay(b.events); !first.IsZero() {
		requests = candleRequests(b.candleUIDs(base), first.AddDate(0, 0, -historyLead), syncedTo)
	}
	return append(requests, candleRequests(b.targetCandleUIDs(base), recentStart(now), syncedTo)...)
}

// candlesSyncedTo — до какого дня скачаны свечи: uid → день из sync_state.
func (l *Loader) candlesSyncedTo(ctx context.Context) (map[string]time.Time, error) {
	states, err := l.st.SyncStates(ctx, candlesSource)
	if err != nil {
		return nil, err
	}
	syncedTo := make(map[string]time.Time, len(states))
	for _, st := range states {
		day, err := time.Parse(time.DateOnly, st.SyncedTo)
		if err != nil {
			return nil, fmt.Errorf("sync state %s: %w", st.Key, err)
		}
		syncedTo[st.Key] = day
	}
	return syncedTo, nil
}

// downloadCandles скачивает свечи по запросам и после каждого инструмента записывает
// в sync_state сегодняшний день — даже если свечей не пришло или брокер инструмента не знает:
// бумаги без торгов не запрашиваются каждый раз с начала.
// Инструменты качаются одновременно (одновременность и частоту держит клиент). Ошибка брокера
// по инструменту не останавливает остальные, в результате — первая по порядку requests;
// ошибка marshal или записи в базу останавливает всё.
func (l *Loader) downloadCandles(ctx context.Context, requests []candleRequest, now time.Time) error {
	today := series.Day(now).Format(time.DateOnly)
	type result struct {
		saved    int
		notFound bool
		err      error
	}
	results := make([]result, len(requests))
	g, gctx := errgroup.WithContext(ctx)
	for i, req := range requests {
		g.Go(func() error {
			candles, err := l.api().GetCandles(gctx, req.UID, req.From, now, tinvest.CandleIntervalDay)
			if isNotFound(err) {
				candles, err = &tinvest.Candles{}, nil
				results[i].notFound = true
			}
			if err != nil {
				results[i].err = fmt.Errorf("candles %s: %w", req.UID, err)
				return nil
			}
			rows := make([]store.Candle, 0, len(candles.Candles))
			for _, c := range candles.Candles {
				raw, err := json.Marshal(c)
				if err != nil {
					return fmt.Errorf("marshal candle %s: %w", req.UID, err)
				}
				rows = append(rows, store.Candle{UID: req.UID, Day: series.Day(c.Time).Format(time.DateOnly), Raw: raw})
			}
			if err := l.st.SaveCandles(gctx, rows); err != nil {
				return fmt.Errorf("save candles %s: %w", req.UID, err)
			}
			if err := l.st.SaveSyncStates(gctx, []store.SyncState{{Source: candlesSource, Key: req.UID, SyncedTo: today}}); err != nil {
				return fmt.Errorf("save candles state %s: %w", req.UID, err)
			}
			results[i].saved = len(rows)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	var firstErr error
	saved, notFound, failed := 0, 0, 0
	for _, r := range results {
		switch {
		case r.err != nil:
			if firstErr == nil {
				firstErr = r.err
			}
			failed++
		case r.notFound:
			notFound++
		}
		saved += r.saved
	}
	l.logger.Info("candles synced", "instruments", len(requests), "saved", saved, "not_found", notFound, "failed", failed)
	return firstErr
}

// readCandles читает свечи инструмента uid с дня from по день to из базы.
func (l *Loader) readCandles(ctx context.Context, uid string, from, to time.Time) ([]tinvest.Candle, error) {
	rows, err := l.st.Candles(ctx, uid, series.Day(from).Format(time.DateOnly), series.Day(to).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	candles := make([]tinvest.Candle, 0, len(rows))
	for _, row := range rows {
		var c tinvest.Candle
		if err := json.Unmarshal(row.Raw, &c); err != nil {
			return nil, fmt.Errorf("unmarshal candle %s %s: %w", uid, row.Day, err)
		}
		candles = append(candles, c)
	}
	return candles, nil
}
