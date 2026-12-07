package pnl

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

func TestValuesCorrection(t *testing.T) {
	start := time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC)
	closing, half, today := start.AddDate(0, 0, 100), start.AddDate(0, 0, 182), start.AddDate(0, 0, 365)
	in := Input{
		Events: []ledger.Event{
			// в первый день внесли 1000 и купили 10 шт. по 100.
			event("acc", ledger.KindDeposit, "", "1000", "", start),
			event("acc", ledger.KindBuy, "a", "-1000", "10", start),
			// через год продали 5 шт. по 121.
			event("acc", ledger.KindSell, "a", "605", "5", today),
			// ИИС: внесли 1000, при закрытии вывели 180 — последняя операция счёта.
			event("iis", ledger.KindDeposit, "", "1000", "", start),
			event("iis", ledger.KindWithdrawal, "", "-180", "", closing),
		},
		// цена 100 → 110 через полгода → 121 через год.
		Prices: map[string]series.Series{"a": {price(start, "100"), price(half, "110"), price(today, "121")}},
		BrokerCash: map[string]decimal.Decimal{
			// у брокера 605 рублей, у нас 605 — расхождения нет.
			"acc": decimal.RequireFromString("605"),
			// закрытый ИИС: у брокера 0, у нас 820 — брокер не отдал налог при закрытии, расхождение −820.
			"iis": decimal.Zero,
		},
		Base: "RUB",
	}

	_, values, err := Values(in, []string{"acc", "iis"}, start, today)
	if err != nil {
		t.Fatal(err)
	}
	at := func(d time.Time) decimal.Decimal {
		p, _ := values.At(d)
		return p.Value
	}
	verify(t, []check{
		// до закрытия ИИС поправки нет — 1000 + 1000.
		{"начало", at(start), "2000"},
		{"накануне закрытия", at(closing.AddDate(0, 0, -1)), "2000"},
		// с дня закрытия −820: 1000 + 820 − 820.
		{"в день закрытия", at(closing), "1000"},
		{"конец", at(today), "1210"},
	})
	// поправка не уводит стоимость в минус.
	for _, p := range values {
		if p.Value.IsNegative() {
			t.Errorf("стоимость %s: %s < 0", p.Date.Format(time.DateOnly), p.Value)
		}
	}
}
