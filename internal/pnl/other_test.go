package pnl

import (
	"testing"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
)

// «Операции по счёту»: данные выдуманные, живых операций OTHER у автора нет. Первая — с заполненной
// бумагой («a»): на позицию она не ложится, цена бумаге не нужна.
func TestForOther(t *testing.T) {
	events := []ledger.Event{
		event("acc", ledger.KindDeposit, "", "100000", "", march(1)),
		event("acc", ledger.KindOther, "", "-500", "", march(1)), // до периода
		event("acc", ledger.KindOther, "a", "250", "", march(3)),
		event("acc", ledger.KindOther, "", "-70.50", "", march(4)),
		event("acc", ledger.KindOvernight, "", "3", "", march(5)),
		event("acc", ledger.KindFee, "", "-99", "", march(6)),
	}
	in := Input{Events: events, Base: "RUB"}
	p, err := For(in, []string{"acc"}, march(2), march(10))
	if err != nil {
		t.Fatal(err)
	}
	// 250 − 70,50 = 179,50; деньги 99 500 → 99 500 + 179,50 + 3 − 99.
	totals := p.Totals(false)
	verify(t, []check{
		{"прочее", p.Other, "179.50"},
		{"овернайт", p.Overnight, "3"},
		{"без бумаги", p.AccountLevel, "-99"},
		{"стоимость", sumOf(p).value, "99583.50"},
		{"на начало", p.Start, "99500"},
		{"итоги: прочее", totals.Other, "179.50"},
	})
	for _, pos := range p.Positions {
		if pos.Key != "RUB" {
			t.Errorf("лишняя позиция %s", pos.Key)
		}
	}

	c := CostsFor(events, []string{"acc"}, march(2), march(10))
	verify(t, []check{{"комиссии", c.Fees(), "-99"}, {"налоги", c.Taxes(), "0"}})
}
