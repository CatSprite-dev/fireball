package pnl

import (
	"testing"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
)

func TestCostsFor(t *testing.T) {
	events := []ledger.Event{
		// до периода (1 марта): не входят.
		event("acc", ledger.KindBuy, "a", "-5000", "50", march(1)),
		event("acc", ledger.KindFee, "a", "-15", "", march(1)),
		event("acc", ledger.KindTax, "", "-100", "", march(1)),
		// в периоде: покупка 10 000 и продажа 6 000, комиссии за них 30 и 18.
		event("acc", ledger.KindBuy, "a", "-10000", "100", march(5)),
		event("acc", ledger.KindFee, "a", "-30", "", march(5)),
		event("acc", ledger.KindSell, "a", "6000", "50", march(6)),
		event("acc", ledger.KindFee, "a", "-18", "", march(6)),
		// обслуживание 99 и его возврат 99 — с плюсом; ещё обслуживание 199.
		event("acc", ledger.KindFee, "", "-99", "", march(7)),
		event("acc", ledger.KindFee, "", "99", "", march(8)),
		event("acc", ledger.KindFee, "", "-199", "", march(9)),
		// налог с дивидендов 13 (с бумагой), НДФЛ 260 и его коррекция +60 (без бумаги).
		event("acc", ledger.KindDividend, "a", "100", "", march(10)),
		event("acc", ledger.KindTax, "a", "-13", "", march(10)),
		event("acc", ledger.KindTax, "", "-260", "", march(11)),
		event("acc", ledger.KindTax, "", "60", "", march(12)),
		// другой счёт не выбран.
		event("other", ledger.KindFee, "", "-1000", "", march(7)),
	}

	got := CostsFor(events, []string{"acc"}, march(2), march(31))
	verify(t, []check{
		{"комиссии за сделки", got.TradeFees, "-48"},
		{"комиссии без бумаги", got.AccountFees, "-199"},
		{"все комиссии", got.Fees(), "-247"},
		{"налоги с выплат", got.IncomeTaxes, "-13"},
		{"налоги без бумаги", got.OtherTaxes, "-200"},
		{"все налоги", got.Taxes(), "-213"},
	})

	// без бумаги — то же, что AccountLevel периода у For.
	money := []ledger.Event{event("acc", ledger.KindDeposit, "", "1000", "", march(1))}
	for _, e := range events {
		if e.AccountID == "acc" && e.AssetUID == "" {
			money = append(money, e)
		}
	}
	p, err := For(Input{Events: money, Base: "RUB"}, []string{"acc"}, march(2), march(31))
	if err != nil {
		t.Fatal(err)
	}
	c := CostsFor(money, []string{"acc"}, march(2), march(31))
	if sum := c.AccountFees.Add(c.OtherTaxes); !sum.Equal(p.AccountLevel) {
		t.Errorf("без бумаги %s, AccountLevel %s", sum, p.AccountLevel)
	}
	if !p.AccountLevel.Equal(decimal.NewFromInt(-399)) {
		t.Errorf("AccountLevel = %s, want -399", p.AccountLevel)
	}
}
