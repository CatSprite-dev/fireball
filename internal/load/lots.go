package load

import (
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// SellLot — инструмент бумаги, который брокер даёт продать, и цена его лота в рублях с днём цены.
type SellLot struct {
	Entry ExchangeEntry
	Price series.Point
}

// TargetLotPrice — цена одного лота инструмента цели t в рублях и день цены: последняя свеча × лот,
// из валюты торгов в рубли по последнему курсу. Облигация: % × номинал / 100 + НКД; для бумаги
// из книги номинал и НКД — как считает snapshot, для новой — из справочника биржи, в валюте номинала.
// false — цены нет: свечей нет, инструмента нет в справочнике или нет курса валюты.
func (d *Data) TargetLotPrice(t Target) (series.Point, bool) {
	i := slices.IndexFunc(d.Exchange, func(e ExchangeEntry) bool { return e.UID == t.UID })
	last, ok := d.TargetPrices[t.UID]
	if !ok || i < 0 || d.Exchange[i].Lot <= 0 || !last.Value.IsPositive() {
		return series.Point{}, false
	}
	entry := d.Exchange[i]
	lot := decimal.NewFromInt(int64(entry.Lot))
	unit, currency := last.Value, entry.Currency
	if entry.Kind == ExchangeBond {
		if bond, ok := d.Market.Bonds[t.Key]; ok {
			if price, nkd, ok := snapshot.BondPrice(last, bond, d.Today); ok {
				return series.Point{Date: last.Date, Value: price.Value.Add(nkd).Mul(lot)}, true
			}
		}
		unit = last.Value.Mul(entry.Nominal).Div(decimal.NewFromInt(100)).Add(entry.Aci)
		currency = entry.NominalCurrency
	}
	rate, err := d.Portfolio.Rates.Rate(strings.ToUpper(currency), d.Today)
	if err != nil {
		return series.Point{}, false
	}
	return series.Point{Date: last.Date, Value: unit.Mul(rate).Mul(lot)}, true
}

// SellLot — инструмент бумаги key, который брокер даёт продать (рублёвый, если есть: выручка — рубли),
// и цена его лота в рублях: та же цена, что в стоимости позиции (ряд цен книги на сегодня;
// у облигации — % от номинала + НКД, как snapshot), × лот инструмента.
// false — продать нельзя или цены на сегодня нет.
func (d *Data) SellLot(key string) (SellLot, bool) {
	entry, ok := sellable(d.Exchange, key)
	if !ok {
		return SellLot{}, false
	}
	point, ok := d.Market.Prices[key].At(d.Today)
	if !ok {
		return SellLot{}, false
	}
	unit := point.Value
	if entry.Kind == ExchangeBond {
		price, nkd, ok := snapshot.BondPrice(point, d.Market.Bonds[key], d.Today)
		if !ok {
			return SellLot{}, false
		}
		unit = price.Value.Add(nkd)
	}
	if !unit.IsPositive() {
		return SellLot{}, false
	}
	return SellLot{Entry: entry, Price: series.Point{Date: point.Date, Value: unit.Mul(decimal.NewFromInt(int64(entry.Lot)))}}, true
}

// sellable — инструмент бумаги key, который брокер даёт продать: рублёвый, если есть (выручка — рубли).
func sellable(entries []ExchangeEntry, key string) (ExchangeEntry, bool) {
	var found ExchangeEntry
	ok := false
	for _, e := range entries {
		if e.Key != key || !e.SellAvailable || e.Lot <= 0 {
			continue
		}
		if !ok || strings.EqualFold(e.Currency, "rub") && !strings.EqualFold(found.Currency, "rub") {
			found, ok = e, true
		}
	}
	return found, ok
}
