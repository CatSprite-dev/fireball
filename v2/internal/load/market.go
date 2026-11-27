package load

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/fx"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Market — цены и номиналы с НКД по ключам позиций.
type Market struct {
	Prices map[string]series.Series // цена позиции по дням; у облигаций — в % от номинала
	Bonds  map[string]snapshot.Bond // номинал и НКД облигаций по дням — для перевода % в рубли
}

// readMarket — цены в базовой валюте и номиналы с НКД облигаций с from по to на все позиции портфеля.
func (l *Loader) readMarket(ctx context.Context, p *Portfolio, from, to time.Time) (*Market, error) {
	start := time.Now()
	positions := ledger.ByInstrument(p.Events, p.Currencies.ByAsset)
	uidsByKey := uidsByKey(p.Events, p.Currencies.ByAsset)
	tradePrices := ledger.TradePrices(p.Events, p.Currencies.ByAsset)

	instruments, err := l.readInstruments(ctx)
	if err != nil {
		return nil, err
	}
	prices, err := l.loadPrices(ctx, positions, uidsByKey, tradePrices, p.Rates, instruments, from, to)
	if err != nil {
		return nil, err
	}
	bonds, err := l.loadBonds(ctx, positions, uidsByKey, from, to)
	if err != nil {
		return nil, err
	}
	l.logger.Info("market loaded", "positions", len(positions), "bonds", len(bonds), "duration", time.Since(start))
	return &Market{Prices: prices, Bonds: bonds}, nil
}

// uidsByKey — инструменты каждой позиции: сначала тот, по которому была последняя операция,
// при равных датах — по uid. Так series.Merge первой берёт свечу инструмента, которым пользуются сейчас.
func uidsByKey(events []ledger.Event, currencyByAsset map[string]string) map[string][]string {
	lastUsed := make(map[string]time.Time)
	for _, e := range events {
		if e.InstrumentUID != "" && e.Date.After(lastUsed[e.InstrumentUID]) {
			lastUsed[e.InstrumentUID] = e.Date
		}
	}

	result := make(map[string][]string)
	for uid, key := range ledger.PageKeys(events, currencyByAsset) {
		result[key] = append(result[key], uid)
	}
	for _, uids := range result {
		slices.SortFunc(uids, func(a, b string) int {
			if c := lastUsed[b].Compare(lastUsed[a]); c != 0 {
				return c
			}
			return strings.Compare(a, b)
		})
	}
	return result
}

func (l *Loader) loadPrices(ctx context.Context, positions map[string]*ledger.Flows, uidsByKey map[string][]string, tradePrices map[string]series.Series, rates *fx.Rates, instruments map[string]tinvest.Instrument, from, to time.Time) (map[string]series.Series, error) {
	prices := make(map[string]series.Series)
	for key, f := range positions {
		if f.Kind == ledger.InstrumentCurrency {
			if s, ok := rates.Series(key); ok {
				prices[key] = s
			}
			continue
		}
		var parts []series.Series
		for _, uid := range uidsByKey[key] {
			candles, err := l.readCandles(ctx, uid, from, to)
			if err != nil {
				return nil, err
			}
			if len(candles) == 0 {
				continue
			}
			points, err := convert.ToPoints(candles, decimal.NewFromInt(1))
			if err != nil {
				return nil, fmt.Errorf("prices %s: %w", uid, err)
			}
			if f.Kind != ledger.InstrumentBond {
				inst, ok := instruments[uid]
				if !ok {
					return nil, fmt.Errorf("instrument %s: not in store", uid)
				}
				points, err = rates.Convert(points, strings.ToUpper(inst.Currency))
				if err != nil {
					return nil, fmt.Errorf("prices %s: %w", uid, err)
				}
			}
			parts = append(parts, points)
		}
		prices[key] = series.Merge(append(parts, tradePrices[key])...)
	}
	return prices, nil
}

func (l *Loader) loadBonds(ctx context.Context, positions map[string]*ledger.Flows, uidsByKey map[string][]string, from, to time.Time) (map[string]snapshot.Bond, error) {
	bonds := make(map[string]snapshot.Bond)
	for key, f := range positions {
		if f.Kind != ledger.InstrumentBond {
			continue
		}
		var nominals, nkds []series.Series
		for _, uid := range uidsByKey[key] {
			list, err := l.readAccrued(ctx, uid, from, to)
			if err != nil {
				return nil, err
			}
			if len(list) == 0 {
				continue
			}
			nominal, nkd, err := convert.ToAccrued(list)
			if err != nil {
				return nil, fmt.Errorf("accrued %s: %w", uid, err)
			}
			nominals, nkds = append(nominals, nominal), append(nkds, nkd)
		}
		bonds[key] = snapshot.Bond{Nominal: series.Merge(nominals...), NKD: series.Merge(nkds...)}
	}
	return bonds, nil
}
