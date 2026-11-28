package pnl

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
)

func TestUnexplained(t *testing.T) {
	today := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	deposit := func(account, amount string) ledger.Event {
		return ledger.Event{
			AccountID:     account,
			Date:          time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC),
			OperationKind: ledger.KindDeposit,
			Amount:        money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount:    money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
	}
	in := Input{
		Events: []ledger.Event{deposit("open", "1000"), deposit("closed", "820"), deposit("piggy", "632.39")},
		BrokerCash: map[string]decimal.Decimal{
			// открытый счёт: у брокера 1000 рублей, у нас 1000 — расхождения нет.
			"open": decimal.RequireFromString("1000"),
			// закрытый счёт: у брокера 0, а у нас осталось 820 — брокер не отдал операцию.
			"closed": decimal.Zero,
			// открытый: у брокера 499.50, у нас 632.39 — расхождение −132.89.
			"piggy": decimal.RequireFromString("499.5"),
		},
		Base: "RUB",
	}

	checks := []struct {
		name     string
		accounts []string
		want     string
	}{
		{"все счета", []string{"open", "closed", "piggy"}, "-952.89"},
		{"только открытый без расхождения", []string{"open"}, "0"},
		{"только закрытый", []string{"closed"}, "-820"},
		{"ничего не выбрано", nil, "0"},
	}
	for _, c := range checks {
		if got := Unexplained(in, c.accounts, today); !got.Equal(decimal.RequireFromString(c.want)) {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestUnexplainedWithoutBrokerData(t *testing.T) {
	start := time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC)
	today := start.AddDate(0, 0, 8)
	in := Input{
		Events: []ledger.Event{
			event("known", ledger.KindDeposit, "", "1000", "", start),
			event("unknown", ledger.KindDeposit, "", "500", "", start),
		},
		// у брокера по «known» 900 — расхождение −100; по «unknown» данных нет.
		BrokerCash: map[string]decimal.Decimal{"known": decimal.RequireFromString("900")},
		Base:       "RUB",
	}

	// счёт без данных брокера пропускается: нет данных — не ноль рублей.
	if got := Unexplained(in, []string{"unknown"}, today); !got.IsZero() {
		t.Errorf("unknown: got %s, want 0", got)
	}
	if got := Unexplained(in, []string{"known", "unknown"}, today); !got.Equal(decimal.NewFromInt(-100)) {
		t.Errorf("оба счёта: got %s, want -100", got)
	}
	// и стоимость по дням без поправки: 500 каждый день.
	_, values, err := Values(in, []string{"unknown"}, start, today)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range values {
		if !p.Value.Equal(decimal.NewFromInt(500)) {
			t.Errorf("unknown %s: %s, want 500", p.Date.Format(time.DateOnly), p.Value)
		}
	}
}
