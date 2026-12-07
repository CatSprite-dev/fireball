package pnl

import (
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// Ряды позиции за период 5–10 марта: 10 акций куплены 1 марта по 100, 7 марта цена 110, 8 марта
// дивиденд 30 и налог 4, 10 марта докуплено 10 по 110. Накануне периода (4 марта) 1000, в конце 2200;
// покупки 1100, вернула позиция 26. Прибыль из For сходится с рядами: 2200 − 1000 − 1100 + 26 = 126.
// Рубли позицией не считаются, пополнение на позицию не ложится.
func TestDays(t *testing.T) {
	in := Input{
		Events: []ledger.Event{
			event("acc", ledger.KindDeposit, "", "3000", "", march(1)),
			event("acc", ledger.KindBuy, "a", "-1000", "10", march(1)),
			event("acc", ledger.KindDividend, "a", "30", "", march(8)),
			event("acc", ledger.KindTax, "a", "-4", "", march(8)),
			event("acc", ledger.KindBuy, "a", "-1100", "10", march(10)),
		},
		Prices: map[string]series.Series{"a": {price(march(1), "100"), price(march(7), "110")}},
		Base:   "RUB",
	}
	days, err := Days(in, []string{"acc"}, march(5), march(10))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := days["RUB"]; ok || len(days) != 1 {
		t.Fatalf("ключи %v, want только a", days)
	}
	a := days["a"]
	if len(a.Values) != 7 || !a.Values[0].Date.Equal(march(4)) || a.Values[0].Value.String() != "1000" || a.Values[6].Value.String() != "2200" {
		t.Errorf("стоимость %v, want 7 дней с 4 марта, 1000 … 2200", a.Values)
	}
	if len(a.Bought) != 1 || !a.Bought[0].Date.Equal(march(10)) || a.Bought[0].Value.String() != "1100" {
		t.Errorf("покупки %v, want 1100 10 марта", a.Bought)
	}
	if len(a.Returned) != 1 || !a.Returned[0].Date.Equal(march(8)) || a.Returned[0].Value.String() != "26" {
		t.Errorf("вернула %v, want 26 8 марта", a.Returned)
	}
	if a.Short {
		t.Error("Short без коротких продаж")
	}

	p, err := For(in, []string{"acc"}, march(5), march(10))
	if err != nil {
		t.Fatal(err)
	}
	for _, pos := range p.Positions {
		if pos.Key != "a" {
			continue
		}
		fromDays := a.Values[6].Value.Sub(a.Values[0].Value).Sub(a.Bought[0].Value).Add(a.Returned[0].Value)
		if !pos.Profit().Equal(fromDays) || fromDays.String() != "126" {
			t.Errorf("прибыль For %s, по рядам %s, want 126", pos.Profit(), fromDays)
		}
	}
}

// Короткая продажа по событиям, не по концу дня: 6 марта продано 1 утром и куплено 1 днём
// (внутри дня −1, к вечеру 0), 8 марта куплено 1. В периоде с 7 марта шорта нет: накануне количество 0,
// дальше только покупка. В периоде с 1 марта есть; с 7-го, если шорт тянется с прошлого дня, тоже есть.
func TestDaysShort(t *testing.T) {
	later := func(e ledger.Event) ledger.Event {
		e.Date = e.Date.Add(time.Hour)
		return e
	}
	prices := map[string]series.Series{"a": {price(march(1), "100")}}
	intraday := Input{
		Events: []ledger.Event{
			event("acc", ledger.KindSell, "a", "100", "1", march(6)),
			later(event("acc", ledger.KindBuy, "a", "-100", "1", march(6))),
			event("acc", ledger.KindBuy, "a", "-100", "1", march(8)),
		},
		Prices: prices, Base: "RUB",
	}
	overnight := Input{
		Events: []ledger.Event{
			event("acc", ledger.KindSell, "a", "100", "1", march(5)),
			event("acc", ledger.KindBuy, "a", "-100", "1", march(9)),
		},
		Prices: prices, Base: "RUB",
	}
	for _, c := range []struct {
		name string
		in   Input
		from time.Time
		want bool
	}{
		{"внутри дня, период с 1 марта", intraday, march(1), true},
		{"внутри дня, период с 7 марта", intraday, march(7), false},
		{"накануне периода количество −1", overnight, march(7), true},
	} {
		days, err := Days(c.in, []string{"acc"}, c.from, march(10))
		if err != nil {
			t.Fatal(err)
		}
		if got := days["a"].Short; got != c.want {
			t.Errorf("%s: Short = %v, want %v", c.name, got, c.want)
		}
	}
}
