package load

import (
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

// assemble собирает данные для расчётов из книги и уже прочитанных свечей и НКД (uid → записи брокера):
// курсы валют, суммы событий в базовой валюте, ноги обмена, цены позиций, номиналы облигаций, индексы,
// деньги у брокера по счетам, каталог (логотипы — только скачанные). Без базы и сети; книгу не меняет.
func assemble(b *book, candles map[string][]tinvest.Candle, accrued map[string][]tinvest.AccruedInterest, base string, today time.Time) (*Data, error) {
	events := slices.Clone(b.events)
	rates, err := assembleRates(events, b.cur, candles, base)
	if err != nil {
		return nil, fmt.Errorf("rates: %w", err)
	}
	if err := ledger.ApplyBase(events, rates); err != nil {
		return nil, err
	}
	events = ledger.AddCurrencyLegs(events, b.cur.ByAsset)

	positions := ledger.ByInstrument(events, b.cur.ByAsset)
	byKey := uidsByKey(events, b.cur.ByAsset)
	prices, err := assemblePrices(positions, byKey, ledger.TradePrices(events, b.cur.ByAsset), rates, b.instruments, candles)
	if err != nil {
		return nil, err
	}
	bonds, err := assembleBonds(positions, byKey, accrued)
	if err != nil {
		return nil, err
	}

	// Индекса может не быть у брокера: без него данные собираются, сравнение с ним вернёт ошибку.
	indexes := make(map[string]series.Series, len(IndexTickers))
	for _, ticker := range IndexTickers {
		uid, ok := b.indexUIDs[ticker]
		if !ok {
			continue
		}
		points, err := convert.ToPoints(candles[uid], decimal.NewFromInt(1))
		if err != nil {
			return nil, fmt.Errorf("%s points: %w", ticker, err)
		}
		indexes[ticker] = points
	}

	cash, err := brokerCash(b.accounts, b.cur, base)
	if err != nil {
		return nil, err
	}

	catalog := b.catalog(base)
	for key, entry := range catalog {
		if !b.logos[entry.Logo] {
			entry.Logo = ""
			catalog[key] = entry
		}
	}

	return &Data{
		Portfolio:  &Portfolio{Accounts: b.accounts, Events: events, Currencies: b.cur, Rates: rates},
		Market:     &Market{Prices: prices, Bonds: bonds},
		Indexes:    indexes,
		BrokerCash: cash,
		Catalog:    catalog,
		Today:      today,
	}, nil
}

// brokerCash — деньги в базовой валюте у брокера по счетам: позиции base в портфеле брокера.
// У закрытого счёта портфеля нет — у брокера на нём 0.
func brokerCash(accounts []Account, cur convert.Currencies, base string) (map[string]decimal.Decimal, error) {
	result := make(map[string]decimal.Decimal, len(accounts))
	for _, a := range accounts {
		cash := decimal.Zero
		if a.Portfolio != nil {
			for _, pos := range a.Portfolio.Positions {
				if cur.ByUID[pos.InstrumentUID] != base {
					continue
				}
				quantity, err := convert.ToDecimal(pos.Quantity.Units, pos.Quantity.Nano)
				if err != nil {
					return nil, fmt.Errorf("account %s: %s position: %w", a.Account.ID, base, err)
				}
				cash = cash.Add(quantity)
			}
		}
		result[a.Account.ID] = cash
	}
	return result, nil
}

// assembleRates — курсы нужных событиям валют по свечам их биржевых инструментов.
func assembleRates(events []ledger.Event, cur convert.Currencies, candles map[string][]tinvest.Candle, base string) (*fx.Rates, error) {
	needed := neededCurrencies(events, cur, base)
	if len(needed) == 0 {
		return fx.New(base, nil), nil
	}

	points := make(map[string]series.Series, len(needed))
	for currency := range needed {
		instrument, ok := cur.Exchange[currency]
		if !ok {
			return nil, fmt.Errorf("no exchange instrument for currency %s", currency)
		}
		currencyPoints, err := convert.ToPoints(candles[instrument.UID], instrument.Nominal)
		if err != nil {
			return nil, fmt.Errorf("points %s: %w", currency, err)
		}
		points[currency] = currencyPoints
	}
	return fx.New(base, points), nil
}

// assemblePrices — цена каждой позиции в базовой валюте: свечи всех её инструментов, склеенные
// с ценами сделок. Валюта — по курсу; облигации — в % от номинала, без перевода.
func assemblePrices(positions map[string]*ledger.Flows, uidsByKey map[string][]string, tradePrices map[string]series.Series, rates *fx.Rates, instruments map[string]tinvest.Instrument, candles map[string][]tinvest.Candle) (map[string]series.Series, error) {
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
			if len(candles[uid]) == 0 {
				continue
			}
			points, err := convert.ToPoints(candles[uid], decimal.NewFromInt(1))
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

// assembleBonds — номинал и НКД каждой облигации по дням, склеенные по всем её инструментам.
func assembleBonds(positions map[string]*ledger.Flows, uidsByKey map[string][]string, accrued map[string][]tinvest.AccruedInterest) (map[string]snapshot.Bond, error) {
	bonds := make(map[string]snapshot.Bond)
	for key, f := range positions {
		if f.Kind != ledger.InstrumentBond {
			continue
		}
		var nominals, nkds []series.Series
		for _, uid := range uidsByKey[key] {
			if len(accrued[uid]) == 0 {
				continue
			}
			nominal, nkd, err := convert.ToAccrued(accrued[uid])
			if err != nil {
				return nil, fmt.Errorf("accrued %s: %w", uid, err)
			}
			nominals, nkds = append(nominals, nominal), append(nkds, nkd)
		}
		bonds[key] = snapshot.Bond{Nominal: series.Merge(nominals...), NKD: series.Merge(nkds...)}
	}
	return bonds, nil
}
