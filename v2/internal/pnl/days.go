package pnl

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// Daily — позиция по дням, в базовой валюте, сложено по выбранным счетам. По этим рядам ui считает
// проценты позиции: Values[0] — стоимость накануне периода, ΣBought — покупки за период.
// Тождество: Position.Profit() = Values[последний] − Values[0] − ΣBought + ΣReturned.
type Daily struct {
	Values   series.Series // стоимость на конец каждого дня с накануне from по today; позиции нет — 0
	Bought   series.Series // покупки по дням периода, плюсом: заплачено с НКД
	Returned series.Series // остальные деньги позиции по дням периода: продажи, погашения, выплаты плюсом, налоги и комиссии минусом
	// Short — количество было меньше 0 (короткая продажа) накануне периода или после любого события
	// в периоде, не только на конец дня: стоимость отрицательная, рост по ней не считается.
	Short bool
}

// Moved — было ли у позиции в периоде движение денег: сделка, выплата, налог или комиссия по ней,
// вариационная маржа или экспирация (всё, что попадает в Bought и Returned).
func (d Daily) Moved() bool {
	return len(d.Bought) > 0 || len(d.Returned) > 0
}

// Days — ряды позиций счетов accountIDs за период с from по today по ключам позиций (рубли не позиция).
// Деньги — те же события, что ByInstrument кладёт в прибыль позиции. Нет цены у позиции — ошибка.
func Days(in Input, accountIDs []string, from, today time.Time) (map[string]Daily, error) {
	before := from.AddDate(0, 0, -1)
	events := ledger.Filter(in.Events, accountIDs)
	ledger.SortByDate(events)
	flows := ledger.ByInstrument(events, in.ByAsset)
	rows, gaps := snapshot.Build(flows, in.Prices, in.Bonds, nil, in.Base, before, today)
	if len(gaps) > 0 {
		return nil, fmt.Errorf("days from %s: no price for %d positions, first %s on %s",
			from.Format(time.DateOnly), len(gaps), gaps[0].Key, gaps[0].From.Format(time.DateOnly))
	}

	byDay := make(map[string]map[time.Time]decimal.Decimal, len(flows))
	for key := range flows {
		byDay[key] = make(map[time.Time]decimal.Decimal)
	}
	for _, r := range rows {
		if m := byDay[r.Key]; m != nil {
			day := series.Day(r.Date)
			m[day] = m[day].Add(r.Value)
		}
	}
	result := make(map[string]Daily, len(flows))
	for key, m := range byDay {
		var values series.Series
		for d := before; !d.After(today); d = d.AddDate(0, 0, 1) {
			values = append(values, series.Point{Date: d, Value: m[d]})
		}
		result[key] = Daily{Values: values, Short: wentShort(flows[key].History, before, from, today)}
	}

	for _, e := range events {
		day := series.Day(e.Date)
		if day.Before(from) || day.After(today) {
			continue
		}
		key := ledger.PositionKey(e, in.ByAsset)
		d, ok := result[key]
		if !ok {
			continue
		}
		switch e.OperationKind {
		case ledger.KindBuy:
			d.Bought = addOn(d.Bought, day, e.BaseAmount.Amount.Neg())
		case ledger.KindSell, ledger.KindDividend, ledger.KindCoupon, ledger.KindRedemption, ledger.KindAmortization,
			ledger.KindFee, ledger.KindTax, ledger.KindVariationMargin, ledger.KindExpiration:
			d.Returned = addOn(d.Returned, day, e.BaseAmount.Amount)
		default:
			continue
		}
		result[key] = d
	}
	return result, nil
}

// wentShort — было ли количество меньше 0 на конец дня before или после любого события с from по today.
func wentShort(history ledger.History, before, from, today time.Time) bool {
	if history.At(series.EndOfDay(before)).IsNegative() {
		return true
	}
	for _, h := range history {
		day := series.Day(h.Date)
		if !day.Before(from) && !day.After(today) && h.Quantity.IsNegative() {
			return true
		}
	}
	return false
}

// addOn прибавляет amount к точке дня day; ряд идёт по возрастанию дней, events — по дате.
func addOn(s series.Series, day time.Time, amount decimal.Decimal) series.Series {
	if n := len(s); n > 0 && s[n-1].Date.Equal(day) {
		s[n-1].Value = s[n-1].Value.Add(amount)
		return s
	}
	return append(s, series.Point{Date: day, Value: amount})
}
