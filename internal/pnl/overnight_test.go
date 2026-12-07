package pnl

import (
	"testing"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
)

// Овернайт: данные выдуманные, живых операций у автора нет. Размещение и возврат — с заполненной
// бумагой («repo»): на позицию они не ложатся, цена бумаге не нужна.
func overnightEvents() []ledger.Event {
	return []ledger.Event{
		event("acc", ledger.KindDeposit, "", "100000", "", march(1)),
		// цикл: размещение 50 000, на следующий день возврат 50 000 + доход 12,34.
		event("acc", ledger.KindOvernight, "repo", "-50000", "", march(3)),
		event("acc", ledger.KindOvernight, "repo", "50012.34", "", march(4)),
		// комиссия 1,50 и отдельный доход 3.
		event("acc", ledger.KindOvernight, "", "-1.50", "", march(4)),
		event("acc", ledger.KindOvernight, "", "3", "", march(5)),
		event("acc", ledger.KindFee, "", "-99", "", march(6)),
	}
}

func TestForOvernight(t *testing.T) {
	in := Input{Events: overnightEvents(), Base: "RUB"}
	p, err := For(in, []string{"acc"}, march(2), march(10))
	if err != nil {
		t.Fatal(err)
	}
	// 12,34 − 1,50 + 3 = 13,84; деньги 100 000 → 100 000 + 13,84 − 99.
	totals := p.Totals(false)
	verify(t, []check{
		{"овернайт", p.Overnight, "13.84"},
		{"без бумаги", p.AccountLevel, "-99"},
		{"стоимость", sumOf(p).value, "99914.84"},
		{"на начало", p.Start, "100000"},
		{"итоги: овернайт", totals.Overnight, "13.84"},
	})
	for _, pos := range p.Positions {
		if pos.Key != "RUB" {
			t.Errorf("лишняя позиция %s", pos.Key)
		}
	}

	c := CostsFor(in.Events, []string{"acc"}, march(2), march(10))
	verify(t, []check{{"комиссии", c.Fees(), "-99"}, {"налоги", c.Taxes(), "0"}})
}

// Цикл «размещение −X, возврат +X + доход» даёт в сумме ровно доход; в день размещения — −X.
// События — только по день today включительно, как у For в окне (today — последний день данных).
func TestForOvernightCycle(t *testing.T) {
	tests := []struct {
		name   string
		events int
		today  int
		want   string
	}{
		{"день размещения", 2, 3, "-50000"},
		{"после возврата", 3, 4, "12.34"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := Input{Events: overnightEvents()[:tt.events], Base: "RUB"}
			p, err := For(in, []string{"acc"}, march(2), march(tt.today))
			if err != nil {
				t.Fatal(err)
			}
			verify(t, []check{{"овернайт", p.Overnight, tt.want}})
		})
	}
}
