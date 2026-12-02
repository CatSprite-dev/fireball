package load

import (
	"context"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Read собирает данные только из базы, без запросов к брокеру: книга, окно истории
// (с первой операции минус historyLead дней по сегодня), свечи и НКД нужных инструментов и целей, assemble,
// справочник биржи.
func (l *Loader) Read(ctx context.Context) (*Data, error) {
	start := time.Now()
	today := series.Day(time.Now())

	b, err := l.readBook(ctx)
	if err != nil {
		return nil, err
	}

	from := ledger.FirstDay(b.events)
	if from.IsZero() {
		from = today
	}
	from = from.AddDate(0, 0, -historyLead)

	for _, ticker := range IndexTickers {
		if _, ok := b.indexUIDs[ticker]; !ok {
			l.logger.Warn("index not found", "index", ticker)
		}
	}
	candles := make(map[string][]tinvest.Candle)
	for _, uid := range append(b.candleUIDs(l.base), b.targetCandleUIDs(l.base)...) {
		if candles[uid], err = l.readCandles(ctx, uid, from, today); err != nil {
			return nil, err
		}
	}
	accrued := make(map[string][]tinvest.AccruedInterest)
	for uid := range b.bondUIDs() {
		if accrued[uid], err = l.readAccrued(ctx, uid, from, today); err != nil {
			return nil, err
		}
	}

	d, err := assemble(b, candles, accrued, l.base, today)
	if err != nil {
		return nil, err
	}
	if d.Exchange, err = l.readExchange(ctx, b.logos); err != nil {
		return nil, err
	}
	if d.SyncedAt, err = l.readSyncedAt(ctx); err != nil {
		return nil, err
	}
	l.logger.Info("data read", "accounts", len(d.Portfolio.Accounts), "events", len(d.Portfolio.Events),
		"instruments", len(candles), "bonds", len(accrued), "exchange", len(d.Exchange), "duration", time.Since(start))
	return d, nil
}
