package ui

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// Строка «Овернайт» в таблице бумаг: есть, если за период овернайт не 0, и тогда итог прибыли —
// сумма видимых строк. Данные выдуманные: живых операций овернайта у автора нет.
func TestPositionTableOvernight(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	at := func(kind ledger.OperationKind, asset, amount, qty string, day time.Time) ledger.Event {
		e := ledger.Event{
			AccountID:     "acc",
			Date:          time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, msk),
			OperationKind: kind,
			Amount:        money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount:    money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentShare
		}
		if qty != "" {
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	today := date(time.March, 10)

	// в марте: 10 шт. «a» по 100 (сегодня по 120), обслуживание 99; овернайт — размещение 5000,
	// возврат 5000 + 12,34, комиссия 1,50: за период 10,84.
	p := &load.Portfolio{Events: []ledger.Event{
		at(ledger.KindDeposit, "", "10000", "", date(time.January, 10)),
		at(ledger.KindBuy, "a", "-1000", "10", date(time.March, 2)),
		at(ledger.KindOvernight, "", "-5000", "", date(time.March, 3)),
		at(ledger.KindOvernight, "", "5012.34", "", date(time.March, 4)),
		at(ledger.KindOvernight, "", "-1.50", "", date(time.March, 4)),
		at(ledger.KindFee, "", "-99", "", date(time.March, 5)),
	}}
	m := &load.Market{Prices: map[string]series.Series{"a": {
		{Date: date(time.March, 2), Value: decimal.RequireFromString("100")},
		{Date: today, Value: decimal.RequireFromString("120")},
	}}}
	d := data(p, m, nil, today)

	t.Run("за период — строка есть", func(t *testing.T) {
		table, err := positionTable(d, "RUB", date(time.March, 1), []string{"acc"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if table.Overnight != "10.84" {
			t.Errorf("овернайт %q, want 10.84", table.Overnight)
		}
		// видимые строки: «a» +200, рубли 0, без бумаги −99, овернайт +10,84 = 111,84.
		visible := decimal.Zero
		for _, row := range table.Positions {
			visible = visible.Add(decimal.RequireFromString(row.Profit))
		}
		for _, s := range []string{table.AccountLevel, table.Overnight} {
			visible = visible.Add(decimal.RequireFromString(s))
		}
		if table.TotalProfit != "111.84" || visible.StringFixed(2) != table.TotalProfit {
			t.Errorf("итог %s, видимые строки %s; want 111.84", table.TotalProfit, visible.StringFixed(2))
		}
		card, err := overview(d, "RUB", date(time.March, 1), []string{"acc"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if card.Profit != table.TotalProfit {
			t.Errorf("карточка %s, таблица %s", card.Profit, table.TotalProfit)
		}
	})

	t.Run("овернайт вне периода — строки нет", func(t *testing.T) {
		table, err := positionTable(d, "RUB", date(time.March, 5), []string{"acc"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if table.Overnight != "" {
			t.Errorf("овернайт %q, want пусто", table.Overnight)
		}
	})

	t.Run("до копеек 0 — строки нет", func(t *testing.T) {
		tiny := &load.Portfolio{Events: append(p.Events, at(ledger.KindOvernight, "", "0.003", "", date(time.March, 6)))}
		table, err := positionTable(data(tiny, m, nil, today), "RUB", date(time.March, 5), []string{"acc"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if table.Overnight != "" {
			t.Errorf("овернайт %q, want пусто", table.Overnight)
		}
	})
}
