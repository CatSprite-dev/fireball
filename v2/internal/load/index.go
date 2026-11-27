package load

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// readIndex — значения индекса ticker по торговым дням с from по to.
func (l *Loader) readIndex(ctx context.Context, ticker string, from, to time.Time) (series.Series, error) {
	start := time.Now()
	indicatives, err := l.readIndicatives(ctx)
	if err != nil {
		return nil, err
	}
	uid := indexUID(indicatives, ticker)
	if uid == "" {
		return nil, fmt.Errorf("%s not found in indicatives", ticker)
	}

	candles, err := l.readCandles(ctx, uid, from, to)
	if err != nil {
		return nil, fmt.Errorf("%s candles: %w", ticker, err)
	}
	index, err := convert.ToPoints(candles, decimal.NewFromInt(1))
	if err != nil {
		return nil, fmt.Errorf("%s points: %w", ticker, err)
	}
	l.logger.Info("index loaded", "points", len(index), "duration", time.Since(start))
	return index, nil
}

// indexUID — uid индикатива с тикером ticker; пусто, если такого нет.
func indexUID(indicatives []tinvest.Indicative, ticker string) string {
	var uid string
	for _, ind := range indicatives {
		if ind.Ticker == ticker {
			uid = ind.UID
		}
	}
	return uid
}

// storedIndexUIDs — uid индексов IndexTickers по индикативам из базы.
func (l *Loader) storedIndexUIDs(ctx context.Context) ([]string, error) {
	indicatives, err := l.readIndicatives(ctx)
	if err != nil {
		return nil, err
	}
	var uids []string
	for _, ticker := range IndexTickers {
		if uid := indexUID(indicatives, ticker); uid != "" {
			uids = append(uids, uid)
		}
	}
	return uids, nil
}
