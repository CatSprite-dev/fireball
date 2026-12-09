package ledger

import (
	"errors"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/shopspring/decimal"
)

type fakeConverter map[string]decimal.Decimal

func (f fakeConverter) ToBase(m money.Money, _ time.Time) (money.Money, error) {
	rate, ok := f[m.Currency]
	if !ok {
		return money.Money{}, errors.New("no rate")
	}
	return money.Money{Amount: m.Amount.Mul(rate), Currency: "RUB"}, nil
}

func mny(amount, currency string) money.Money {
	return money.Money{Amount: decimal.RequireFromString(amount), Currency: currency}
}

func TestApplyRUB(t *testing.T) {
	conv := fakeConverter{"RUB": decimal.NewFromInt(1), "USD": decimal.NewFromInt(80)}
	events := []Event{
		{OperationID: "rub-op", Amount: mny("-1000", "RUB")},
		{OperationID: "usd-op", Amount: mny("-9.2", "USD")},
	}

	if err := ApplyBase(events, conv); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !events[0].BaseAmount.Amount.Equal(decimal.RequireFromString("-1000")) {
		t.Errorf("rub-op = %s, want -1000", events[0].BaseAmount.Amount)
	}
	if !events[1].BaseAmount.Amount.Equal(decimal.RequireFromString("-736")) {
		t.Errorf("usd-op = %s, want -736", events[1].BaseAmount.Amount)
	}
}

func TestApplyRUBStopsOnError(t *testing.T) {
	conv := fakeConverter{"RUB": decimal.NewFromInt(1)}
	events := []Event{{OperationID: "eur-op", Amount: mny("5", "EUR")}}

	if err := ApplyBase(events, conv); err == nil {
		t.Fatal("want error for currency without rate")
	}
}

// dayConverter — курс валюты к рублю по дню операции.
type dayConverter map[string]map[time.Time]decimal.Decimal

func (c dayConverter) ToBase(m money.Money, date time.Time) (money.Money, error) {
	if m.Currency == "RUB" {
		return money.Money{Amount: m.Amount, Currency: "RUB"}, nil
	}
	rate, ok := c[m.Currency][date]
	if !ok {
		return money.Money{}, errors.New("no rate")
	}
	return money.Money{Amount: m.Amount.Mul(rate), Currency: "RUB"}, nil
}

// Облигация за доллары: НКД переводится в рубли по курсу дня сделки, как и сумма.
// Цифры придуманы (в базе валютных облигаций с НКД нет): номинал 100 $, цена 100%.
// Покупка 10 шт. 2 марта по 80 ₽: 1000 $ + НКД 10 $ = 1010 $ = 80 800 ₽, НКД 800 ₽.
// Продажа 4 шт. 1 апреля по 90 ₽: 400 $ + НКД 20 $ = 420 $ = 37 800 ₽, НКД 1 800 ₽.
// Рублёвая облигация рядом: 10 шт. за 9 800 + НКД 50, продано 4 за 4 000 + НКД 30.
func TestApplyBaseBondAccruedInterest(t *testing.T) {
	buyDay := time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC)
	sellDay := time.Date(2026, time.April, 1, 12, 0, 0, 0, time.UTC)
	conv := dayConverter{"USD": {buyDay: decimal.NewFromInt(80), sellDay: decimal.NewFromInt(90)}}
	trade := func(uid string, kind OperationKind, day time.Time, amount, nkd, currency, qty string) Event {
		return Event{
			OperationID: uid + string(kind), Date: day, OperationKind: kind, InstrumentUID: uid,
			InstrumentKind: InstrumentBond, Quantity: decimal.RequireFromString(qty),
			Amount: mny(amount, currency), AccruedInterest: mny(nkd, currency),
		}
	}
	events := []Event{
		trade("usd-bond", KindBuy, buyDay, "-1010", "10", "USD", "10"),
		trade("usd-bond", KindSell, sellDay, "420", "20", "USD", "4"),
		trade("rub-bond", KindBuy, buyDay, "-9850", "50", "RUB", "10"),
		trade("rub-bond", KindSell, sellDay, "4030", "30", "RUB", "4"),
		// у купона НКД нет: перевод не нужен, ноль в рублях.
		{OperationID: "coupon", Date: sellDay, OperationKind: KindCoupon, InstrumentUID: "usd-bond", Amount: mny("5", "USD")},
	}
	if err := ApplyBase(events, conv); err != nil {
		t.Fatal(err)
	}
	if c := events[4].BaseAccruedInterest; !c.Amount.IsZero() || c.Currency != "RUB" {
		t.Errorf("coupon NKD = %s %s, want 0 RUB", c.Amount, c.Currency)
	}

	flows := ByInstrument(events, nil)
	cases := []struct {
		uid                                  string
		bought, sold, income, cost, realized string
	}{
		// Bought −80 800 + 800 = −80 000; Sold 37 800 − 1 800 = 36 000;
		// Income −800 + 1 800 + купон 5 × 90 = 1 450; Cost 80 000 × 6/10 = 48 000;
		// Realized 36 000 − 80 000 × 4/10 = 4 000.
		{"usd-bond", "-80000", "36000", "1450", "48000", "4000"},
		// как раньше: Bought −9 800, Sold 4 000, Income −50 + 30, Cost 9 800 × 6/10, Realized 4 000 − 3 920.
		{"rub-bond", "-9800", "4000", "-20", "5880", "80"},
	}
	for _, c := range cases {
		f := flows[c.uid]
		got := []decimal.Decimal{f.Bought, f.Sold, f.Income, f.Cost, f.Realized}
		want := []string{c.bought, c.sold, c.income, c.cost, c.realized}
		names := []string{"Bought", "Sold", "Income", "Cost", "Realized"}
		for i := range got {
			if !got[i].Equal(decimal.RequireFromString(want[i])) {
				t.Errorf("%s %s = %s, want %s", c.uid, names[i], got[i], want[i])
			}
		}
	}
}
