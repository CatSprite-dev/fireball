package load

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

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
// операции минус historyLead дней и после каждого инструмента записывает
// в sync_state сегодняшний день — даже если свечей не пришло или брокер инструмента не знает:
// бумаги без торгов не запрашиваются каждый раз с начала.
func (l *Loader) syncCandles(ctx context.Context) error {
	b, err := l.readBook(ctx)
	if err != nil {
		return err
	}
	first := b.firstDay()
	if first.IsZero() {
		return nil
	}

	states, err := l.st.SyncStates(ctx, candlesSource)
	if err != nil {
		return err
	}
	syncedTo := make(map[string]time.Time, len(states))
	for _, st := range states {
		day, err := time.Parse(time.DateOnly, st.SyncedTo)
		if err != nil {
			return fmt.Errorf("sync state %s: %w", st.Key, err)
		}
		syncedTo[st.Key] = day
	}

	now := time.Now()
	today := series.Day(now).Format(time.DateOnly)
	var firstErr error
	saved, notFound, failed := 0, 0, 0
	requests := candleRequests(b.candleUIDs(l.base), first.AddDate(0, 0, -historyLead), syncedTo)
	for _, req := range requests {
		candles, err := l.client.GetCandles(ctx, req.UID, req.From, now, tinvest.CandleIntervalDay)
		if isNotFound(err) {
			candles, err = &tinvest.Candles{}, nil
			notFound++
		}
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("candles %s: %w", req.UID, err)
			}
			failed++
			continue
		}
		rows := make([]store.Candle, 0, len(candles.Candles))
		for _, c := range candles.Candles {
			raw, err := json.Marshal(c)
			if err != nil {
				return fmt.Errorf("marshal candle %s: %w", req.UID, err)
			}
			rows = append(rows, store.Candle{UID: req.UID, Day: series.Day(c.Time).Format(time.DateOnly), Raw: raw})
		}
		if err := l.st.SaveCandles(ctx, rows); err != nil {
			return fmt.Errorf("save candles %s: %w", req.UID, err)
		}
		if err := l.st.SaveSyncStates(ctx, []store.SyncState{{Source: candlesSource, Key: req.UID, SyncedTo: today}}); err != nil {
			return fmt.Errorf("save candles state %s: %w", req.UID, err)
		}
		saved += len(rows)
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
