package pnl

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestTotals(t *testing.T) {
	d := decimal.RequireFromString
	p := Period{
		Positions: []Position{
			{Key: "a", Value: d("1100"), Paper: d("100"), Realized: d("-5"), Income: d("20")},
			{Key: "RUB", Value: d("900")},
		},
		AccountLevel: d("-99"),
		Unexplained:  d("-132.89"),
		Start:        d("1500"),
	}

	all := p.Totals(true)
	verify(t, []check{
		{"за всё время: стоимость", all.Value, "1867.11"},
		{"за всё время: стоимость позиций", all.PositionsValue, "2000"},
		{"за всё время: на начало", all.Start, "1500"},
		{"за всё время: бумажная", all.Paper, "100"},
		{"за всё время: зафиксировано", all.Realized, "-5"},
		{"за всё время: выплаты", all.Income, "20"},
		{"за всё время: без бумаги", all.AccountLevel, "-99"},
		{"за всё время: расхождение", all.Unexplained, "-132.89"},
	})

	period := p.Totals(false)
	verify(t, []check{
		{"за период: стоимость", period.Value, "1867.11"},
		{"за период: стоимость позиций", period.PositionsValue, "2000"},
		{"за период: на начало", period.Start, "1367.11"},
		{"за период: бумажная", period.Paper, "100"},
		{"за период: зафиксировано", period.Realized, "-5"},
		{"за период: выплаты", period.Income, "20"},
		{"за период: без бумаги", period.AccountLevel, "-99"},
		{"за период: расхождение", period.Unexplained, "0"},
	})
}
