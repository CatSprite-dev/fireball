package load

import (
	"errors"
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
// деньги у брокера по счетам, каталог (логотипы — только скачанные), цели и последние цены их инструментов.
// Без базы и сети; книгу не меняет.
func assemble(b *book, candles map[string][]tinvest.Candle, accrued map[string][]tinvest.AccruedInterest, base string, today time.Time) (*Data, error) {
	events := slices.Clone(b.events)
	rates, err := assembleRates(b.rateCurrencies(base), b.targetCurrencies(base), b.cur, candles, base)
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
	bonds, err := assembleBonds(positions, byKey, accrued, b.bondCurrencies, rates, base)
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

	targetPrices := make(map[string]series.Point)
	for _, uid := range b.targetUIDs() {
		points, err := convert.ToPoints(candles[uid], decimal.NewFromInt(1))
		if err != nil {
			return nil, fmt.Errorf("target prices %s: %w", uid, err)
		}
		if len(points) > 0 {
			targetPrices[uid] = series.Sorted(points)[len(points)-1]
		}
	}

	return &Data{
		Portfolio:      &Portfolio{Accounts: b.accounts, Events: events, Currencies: b.cur, Rates: rates},
		Market:         &Market{Prices: prices, Bonds: bonds},
		Indexes:        indexes,
		BrokerCash:     cash,
		Catalog:        catalog,
		OperationNames: b.operationNames(catalog),
		Targets:        b.targets,
		TargetPrices:   targetPrices,
		Today:          today,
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

// assembleRates — курсы валют по свечам их биржевых инструментов: needed — нужные событиям,
// без них данные не собираются; optional — нужные только ценам целей: валюта без биржевого
// инструмента пропускается, у такой цели просто не будет цены.
func assembleRates(needed, optional map[string]bool, cur convert.Currencies, candles map[string][]tinvest.Candle, base string) (*fx.Rates, error) {
	points := make(map[string]series.Series, len(needed)+len(optional))
	for currency := range optional {
		instrument, ok := cur.Exchange[currency]
		if !ok || needed[currency] {
			continue
		}
		currencyPoints, err := convert.ToPoints(candles[instrument.UID], instrument.Nominal)
		if err != nil {
			return nil, fmt.Errorf("points %s: %w", currency, err)
		}
		points[currency] = currencyPoints
	}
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

// convertHistory переводит результат series.Merge на месте. Последняя точка к первому
// изменению количества нужна для оценки, более ранние точки без курса можно пропустить.
func convertHistory(points series.Series, history ledger.History, rate func(time.Time) (decimal.Decimal, error)) (series.Series, error) {
	var required series.Point
	if len(history) > 0 {
		required, _ = points.At(series.Day(history[0].Date))
	}
	start := 0
	for i, p := range points {
		r, err := rate(p.Date)
		if err != nil {
			if errors.Is(err, fx.ErrNoRate) && p.Date.Before(required.Date) {
				// Отсекаем весь префикс, чтобы At не вернул старую цену другого инструмента.
				start = i + 1
				continue
			}
			return nil, err
		}
		points[i].Value = p.Value.Mul(r)
	}
	return points[start:], nil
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
		source := make(map[time.Time]string)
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
				// Неизвестная валюта остаётся ошибкой, даже если все даты перекрыты другим UID.
				if _, err := rates.Rate(strings.ToUpper(inst.Currency), points[0].Date); err != nil && !errors.Is(err, fx.ErrNoRate) {
					return nil, fmt.Errorf("prices %s: %w", uid, err)
				}
				// На одну дату series.Merge берёт первую свечу, даже если у неё нет курса.
				for _, p := range points {
					if _, ok := source[p.Date]; !ok {
						source[p.Date] = uid
					}
				}
			}
			parts = append(parts, points)
		}
		merged := series.Merge(append(parts, tradePrices[key])...)
		if f.Kind == ledger.InstrumentBond {
			prices[key] = merged
			continue
		}
		points, err := convertHistory(merged, f.History, func(day time.Time) (decimal.Decimal, error) {
			uid, ok := source[day]
			if !ok {
				return decimal.NewFromInt(1), nil // цена сделки уже в базовой валюте
			}
			rate, err := rates.Rate(strings.ToUpper(instruments[uid].Currency), day)
			if err != nil {
				return decimal.Zero, fmt.Errorf("prices %s: %w", uid, err)
			}
			return rate, nil
		})
		if err != nil {
			return nil, err
		}
		prices[key] = points
	}
	return prices, nil
}

// assembleBonds — номинал и НКД каждой облигации по дням, склеенные по всем её инструментам, в base.
// Брокер отдаёт их в валюте номинала без её названия: валюта — из currencies (ключ → код), перевод
// по курсу каждого дня. Рублёвые не меняются. Валюта неизвестна или нет нужного курса — ошибка с uid бумаги.
func assembleBonds(positions map[string]*ledger.Flows, uidsByKey map[string][]string, accrued map[string][]tinvest.AccruedInterest, currencies map[string]string, rates *fx.Rates, base string) (map[string]snapshot.Bond, error) {
	bonds := make(map[string]snapshot.Bond)
	for key, f := range positions {
		if f.Kind != ledger.InstrumentBond {
			continue
		}
		uid := key
		if uids := uidsByKey[key]; len(uids) > 0 {
			uid = uids[0]
		}
		currency, ok := currencies[key]
		if !ok {
			return nil, fmt.Errorf("bond %s: nominal currency unknown", uid)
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
		bond := snapshot.Bond{Nominal: series.Merge(nominals...), NKD: series.Merge(nkds...)}
		if currency != base {
			rate := func(day time.Time) (decimal.Decimal, error) { return rates.Rate(currency, day) }
			var err error
			if bond.Nominal, err = convertHistory(bond.Nominal, f.History, rate); err != nil {
				return nil, fmt.Errorf("bond %s nominal in %s: %w", uid, currency, err)
			}
			if bond.NKD, err = convertHistory(bond.NKD, f.History, rate); err != nil {
				return nil, fmt.Errorf("bond %s accrued interest in %s: %w", uid, currency, err)
			}
		}
		bonds[key] = bond
	}
	return bonds, nil
}
