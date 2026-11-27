package load

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// candlesSource — источник свечей в таблице sync_state.
const candlesSource = "candles"

// candlesLead — насколько раньше первой операции начинаются свечи: курсы и цены нужны чуть раньше
// первой сделки, а рынок и индекс читаются с первой операции минус 30 дней.
const candlesLead = 45

// candleRequest — какие свечи докачать: инструмент uid с дня From по сегодня.
type candleRequest struct {
	UID  string
	From time.Time
}

// candleRequests — что докачивать: бумаги из позиций (все их инструменты, как при чтении цен),
// биржевые инструменты нужных валют и индексы. Начало — за день до synced_to: сам synced_to
// скачивается заново (свеча того дня могла быть незакрытой), а лишний день — запас на случай,
// если метка времени свечи раньше начала дня. Инструмент, который ещё не качали, — с первой
// операции минус candlesLead дней.
func candleRequests(events []ledger.Event, cur convert.Currencies, base string, indexUIDs []string, syncedTo map[string]time.Time) []candleRequest {
	if len(events) == 0 {
		return nil
	}
	var first time.Time
	for _, e := range events {
		if first.IsZero() || e.Date.Before(first) {
			first = e.Date
		}
	}
	start := series.Day(first).AddDate(0, 0, -candlesLead)

	uids := make(map[string]bool)
	byKey := uidsByKey(events, cur.ByAsset)
	for key, f := range ledger.ByInstrument(events, cur.ByAsset) {
		if f.Kind == ledger.InstrumentCurrency {
			continue
		}
		for _, uid := range byKey[key] {
			uids[uid] = true
		}
	}
	needed, _ := neededCurrencies(events, cur, base)
	for code := range needed {
		if instrument, ok := cur.Exchange[code]; ok {
			uids[instrument.UID] = true
		}
	}
	for _, uid := range indexUIDs {
		uids[uid] = true
	}

	requests := make([]candleRequest, 0, len(uids))
	for uid := range uids {
		from := start
		if day, ok := syncedTo[uid]; ok {
			from = day.AddDate(0, 0, -1)
		}
		requests = append(requests, candleRequest{UID: uid, From: from})
	}
	slices.SortFunc(requests, func(a, b candleRequest) int { return strings.Compare(a.UID, b.UID) })
	return requests
}

// syncCandles докачивает дневные свечи по candleRequests и после каждого инструмента записывает
// в sync_state сегодняшний день — даже если свечей не пришло или брокер инструмента не знает:
// бумаги без торгов не запрашиваются каждый раз с начала.
func (l *Loader) syncCandles(ctx context.Context) error {
	events, cur, err := l.storedEvents(ctx)
	if err != nil {
		return err
	}
	indexUIDs, err := l.storedIndexUIDs(ctx)
	if err != nil {
		return err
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
	requests := candleRequests(events, cur, l.base, indexUIDs, syncedTo)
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
