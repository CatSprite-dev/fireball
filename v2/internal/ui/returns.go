package ui

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/metrics"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// returns — проценты за период, не годовые, строкой "12.34"; пусто — не посчитать.
type returns struct{ roi, twr string }

// positionReturns — проценты позиции за период по её рядам d (pnl.Days) и прибыли profit:
//   - ROI = прибыль / (стоимость накануне периода + покупки за период);
//   - TWR — metrics.TWR по стоимости позиции с накануне периода: приходы — покупки, уходы — продажи,
//     погашения, выплаты, налоги и комиссии по бумаге. Дни без позиции рост не меняют.
//
// Была короткая продажа (d.Short) — TWR пустой: формула не рассчитана на отрицательную стоимость.
// Позиции в периоде не было — оба пустые.
func positionReturns(profit decimal.Decimal, d pnl.Daily) returns {
	if !active(d) {
		return returns{}
	}
	r := returns{roi: roiOf(profit, d)}
	if !d.Short {
		r.twr = twrOf(d)
	}
	return r
}

// groupReturns — проценты группы по сумме рядов её бумаг, не среднее процентов строк: ROI по всем
// бумагам all, TWR по бумагам без коротких продаж long (таких нет — пусто).
func groupReturns(profit decimal.Decimal, all, long pnl.Daily) returns {
	var r returns
	if active(all) {
		r.roi = roiOf(profit, all)
	}
	if active(long) {
		r.twr = twrOf(long)
	}
	return r
}

// portfolioReturns — проценты итоговой строки: ROI = прибыль / (стоимость накануне периода + пополнения
// за период); TWR портфеля по ряду стоимости pnl.Values с накануне периода (values с from − 1), как у бумаг.
func portfolioReturns(profit, start decimal.Decimal, values series.Series, events []ledger.Event, from, today time.Time) returns {
	var r returns
	in, out := ledger.DepositsAndWithdrawals(events)
	deposited := decimal.Zero
	for _, p := range in {
		if !p.Date.Before(from) && !p.Date.After(today) {
			deposited = deposited.Add(p.Value)
		}
	}
	if base := start.Add(deposited); !base.IsZero() {
		r.roi = profit.Div(base).Mul(decimal.NewFromInt(100)).StringFixed(2)
	}
	if growth := metrics.TWR(values, in, out, from.AddDate(0, 0, -1), today); len(growth) > 0 {
		r.twr = growthPercent(growth[len(growth)-1].Value).StringFixed(2)
	}
	return r
}

// active — была ли позиция в периоде: стоимость хоть в один день или деньги.
func active(d pnl.Daily) bool {
	if len(d.Bought) > 0 || len(d.Returned) > 0 {
		return true
	}
	for _, p := range d.Values {
		if !p.Value.IsZero() {
			return true
		}
	}
	return false
}

// roiOf — ROI: прибыль / (стоимость накануне периода + покупки за период); знаменатель 0 — пусто.
func roiOf(profit decimal.Decimal, d pnl.Daily) string {
	base := d.Values[0].Value.Add(sumValues(d.Bought))
	if base.IsZero() {
		return ""
	}
	return profit.Div(base).Mul(decimal.NewFromInt(100)).StringFixed(2)
}

// twrOf — TWR позиции по всему ряду стоимости, с накануне периода по сегодня.
func twrOf(d pnl.Daily) string {
	start, end := d.Values[0].Date, d.Values[len(d.Values)-1].Date
	growth := metrics.TWR(d.Values, d.Bought, negate(d.Returned), start, end)
	return growthPercent(growth[len(growth)-1].Value).StringFixed(2)
}

// addDaily — сумма рядов двух позиций: стоимость по дням и деньги по дням складываются.
// Ряды стоимости из одного pnl.Days: дни одни и те же. Short у суммы не ставится: какие бумаги
// в неё брать, решает тот, кто складывает.
func addDaily(a, b pnl.Daily) pnl.Daily {
	if a.Values == nil {
		return pnl.Daily{Values: b.Values, Bought: b.Bought, Returned: b.Returned}
	}
	values := slices.Clone(a.Values)
	for i := range values {
		values[i].Value = values[i].Value.Add(b.Values[i].Value)
	}
	return pnl.Daily{Values: values, Bought: sumSeries(a.Bought, b.Bought), Returned: sumSeries(a.Returned, b.Returned)}
}

// sumValues — сумма значений ряда.
func sumValues(s series.Series) decimal.Decimal {
	sum := decimal.Zero
	for _, p := range s {
		sum = sum.Add(p.Value)
	}
	return sum
}

// negate — ряд с обратным знаком.
func negate(s series.Series) series.Series {
	result := make(series.Series, len(s))
	for i, p := range s {
		result[i] = series.Point{Date: p.Date, Value: p.Value.Neg()}
	}
	return result
}

// sumSeries — сумма рядов по дням, по возрастанию даты.
func sumSeries(parts ...series.Series) series.Series {
	byDay := make(map[time.Time]decimal.Decimal)
	for _, s := range parts {
		for _, p := range s {
			byDay[p.Date] = byDay[p.Date].Add(p.Value)
		}
	}
	result := make(series.Series, 0, len(byDay))
	for d, v := range byDay {
		result = append(result, series.Point{Date: d, Value: v})
	}
	slices.SortFunc(result, func(a, b series.Point) int { return a.Date.Compare(b.Date) })
	return result
}
