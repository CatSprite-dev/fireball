package pnl

import "github.com/shopspring/decimal"

// Totals — итоги периода для показа. Value поправлена на расхождение с брокером и совпадает с ним.
// Прибыль — всегда Paper + Realized + Income + AccountLevel + Overnight + Other + Unexplained: за всё время расхождение
// входит в прибыль целиком, в другом периоде стоимость на начало тоже поправлена, и Unexplained = 0.
type Totals struct {
	Value          decimal.Decimal // стоимость позиций сегодня + расхождение
	PositionsValue decimal.Decimal // Σ Value позиций, без поправки на расхождение
	Start          decimal.Decimal // стоимость накануне периода: за всё время без поправки, иначе с поправкой
	Paper          decimal.Decimal // Σ Paper позиций
	Realized       decimal.Decimal // Σ Realized позиций
	Income         decimal.Decimal // Σ Income позиций
	AccountLevel   decimal.Decimal
	Overnight      decimal.Decimal
	Other          decimal.Decimal
	Unexplained    decimal.Decimal // расхождение в прибыли: за всё время — всё, иначе 0
}

// Totals — итоги периода; allTime — период «за всё время».
func (p Period) Totals(allTime bool) Totals {
	t := Totals{Start: p.Start, AccountLevel: p.AccountLevel, Overnight: p.Overnight, Other: p.Other}
	for _, pos := range p.Positions {
		t.PositionsValue = t.PositionsValue.Add(pos.Value)
		t.Paper = t.Paper.Add(pos.Paper)
		t.Realized = t.Realized.Add(pos.Realized)
		t.Income = t.Income.Add(pos.Income)
	}
	t.Value = t.PositionsValue.Add(p.Unexplained)
	if allTime {
		t.Unexplained = p.Unexplained
	} else {
		t.Start = t.Start.Add(p.Unexplained)
	}
	return t
}
