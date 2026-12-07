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

// at — событие счёта acc в рублях в полдень по Москве дня d; asset — акция с uid asset-uid, без asset — деньги.
func at(kind ledger.OperationKind, asset, amount, qty string, d time.Time) ledger.Event {
	e := ledger.Event{
		AccountID:     "acc",
		Date:          time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60)),
		OperationKind: kind,
		Amount:        money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		BaseAmount:    money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
	}
	if asset != "" {
		e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentShare
		e.Quantity = decimal.RequireFromString(qty)
	}
	return e
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// prices — ряд цен из пар «день, цена».
func prices(points ...any) series.Series {
	var s series.Series
	for i := 0; i < len(points); i += 2 {
		s = append(s, series.Point{Date: points[i].(time.Time), Value: decimal.RequireFromString(points[i+1].(string))})
	}
	return s
}

// Проценты бумаг за период (ROI, TWR) на выдуманных данных: один счёт, рубли, акции.
// Цены меняются не в дни сделок, чтобы TWR совпадал с ростом цены и считался в уме.
func TestPositionReturns(t *testing.T) {
	table := func(t *testing.T, events []ledger.Event, market map[string]series.Series, from, today time.Time) PositionTable {
		t.Helper()
		d := data(&load.Portfolio{Events: events}, &load.Market{Prices: market}, nil, today)
		got, err := positionTable(d, "RUB", from, []string{"acc"}, false)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	row := func(t *testing.T, got PositionTable, key string) Position {
		t.Helper()
		for _, r := range got.Positions {
			if r.Key == key {
				return r
			}
		}
		t.Fatalf("нет строки %s", key)
		return Position{}
	}
	group := func(t *testing.T, got PositionTable, kind string) GroupTotal {
		t.Helper()
		for _, g := range got.Groups {
			if g.Kind == kind {
				return g
			}
		}
		t.Fatalf("нет группы %s", kind)
		return GroupTotal{}
	}
	check := func(t *testing.T, name, roi, twr, wantROI, wantTWR string) {
		t.Helper()
		if roi != wantROI || twr != wantTWR {
			t.Errorf("%s: ROI %q, TWR %q; want %q, %q", name, roi, twr, wantROI, wantTWR)
		}
	}

	// 30 дней (накануне 31 октября — 30 ноября): 10 акций по 100 на начало, к 20 ноября цена 110,
	// 30 ноября докуплено 10 по 110. Прибыль 2200 − 1000 − 1100 = 100; ROI = 100 / (1000 + 1100) = 4.76%;
	// TWR = 110 / 100 − 1 = 10%: покупка последнего дня рост не меняет.
	t.Run("докупка в последний день", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindBuy, "a", "-1000", "10", day(2026, time.October, 1)),
			at(ledger.KindBuy, "a", "-1100", "10", day(2026, time.November, 30)),
		}, map[string]series.Series{"a": prices(day(2026, time.October, 1), "100", day(2026, time.November, 20), "110")},
			day(2026, time.November, 1), day(2026, time.November, 30))
		r := row(t, got, "a")
		if r.Profit != "100.00" {
			t.Errorf("прибыль %s, want 100.00", r.Profit)
		}
		check(t, "a", r.ROI, r.TWR, "4.76", "10.00")
	})

	// Март: 10 по 100 на начало; 10 марта цена 110, 11-го докуплено 10 по 110; 20 марта цена 120,
	// 21-го продано 5 по 120 (600); 31 марта цена 130, осталось 15 → 1950.
	// Прибыль 1950 − 1000 − 1100 + 600 = 450; ROI = 450 / 2100 = 21.43%. TWR — рост цены 130 / 100 = 30%:
	// 10 марта 1100 / 1000, 11-го (2200) / (1100 + 1100) = 1, 20-го 2400 / 2200, 21-го (1800 + 600) / 2400 = 1,
	// 31-го 1950 / 1800; 1.1 × 1.0909 × 1.0833 = 1.3.
	t.Run("докупка в середине и частичная продажа", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindBuy, "a", "-1000", "10", day(2026, time.January, 15)),
			at(ledger.KindBuy, "a", "-1100", "10", day(2026, time.March, 11)),
			at(ledger.KindSell, "a", "600", "5", day(2026, time.March, 21)),
		}, map[string]series.Series{"a": prices(
			day(2026, time.January, 15), "100", day(2026, time.March, 10), "110", day(2026, time.March, 20), "120", day(2026, time.March, 31), "130",
		)}, day(2026, time.March, 1), day(2026, time.March, 31))
		r := row(t, got, "a")
		check(t, "a", r.ROI, r.TWR, "21.43", "30.00")
	})

	// Куплено 11 марта 10 по 100; до покупки цена росла с 80 до 100 — это не наш рост. 31 марта цена 120.
	// ROI = 200 / (0 + 1000) = 20%; TWR с дня покупки — 20%, а не 120 / 80 − 1 = 50%: пока позиции нет,
	// стоимость и приход 0, и дни рост не меняют.
	t.Run("куплено посреди периода", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindBuy, "a", "-1000", "10", day(2026, time.March, 11)),
		}, map[string]series.Series{"a": prices(day(2026, time.February, 1), "80", day(2026, time.March, 11), "100", day(2026, time.March, 31), "120")},
			day(2026, time.March, 1), day(2026, time.March, 31))
		r := row(t, got, "a")
		check(t, "a", r.ROI, r.TWR, "20.00", "20.00")
	})

	// Год 2025: на начало 1000 акций по 100 = 100 000; 2 июля цена 150 (стоимость 150 000), в тот же день
	// продано 800 на 120 000, остаток 200 × 150 = 30 000 до конца года. Прибыль 30 000 + 120 000 − 100 000
	// = 50 000; ROI = 50 000 / 100 000 = 50%; TWR: 2 июля (30 000 + 120 000) / 100 000 = 1.5, дальше без
	// изменений — 50%.
	t.Run("год с продажей в середине", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindBuy, "a", "-100000", "1000", day(2024, time.June, 3)),
			at(ledger.KindSell, "a", "120000", "800", day(2025, time.July, 2)),
		}, map[string]series.Series{"a": prices(day(2024, time.June, 3), "100", day(2025, time.July, 2), "150")},
			day(2025, time.January, 1), day(2025, time.December, 31))
		r := row(t, got, "a")
		check(t, "a", r.ROI, r.TWR, "50.00", "50.00")
	})

	// Закрыта в периоде: 10 по 100 на начало, 10 марта цена 120, 16 марта продано всё за 1200.
	// ROI = 200 / 1000 = 20%; TWR = 20%: после продажи стоимость 0, и дни до конца марта рост не меняют.
	t.Run("закрыта в периоде", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindBuy, "a", "-1000", "10", day(2026, time.January, 15)),
			at(ledger.KindSell, "a", "1200", "10", day(2026, time.March, 16)),
		}, map[string]series.Series{"a": prices(day(2026, time.January, 15), "100", day(2026, time.March, 10), "120")},
			day(2026, time.March, 1), day(2026, time.March, 31))
		r := row(t, got, "a")
		if !r.Closed {
			t.Error("позиция не закрыта")
		}
		check(t, "a", r.ROI, r.TWR, "20.00", "20.00")
	})

	// Группа из двух акций: «a» 1000 → 1100 (+10%), «b» 100 → 200 (+100%), без сделок в периоде.
	// Группа — по сумме: 1100 → 1300, ROI и TWR 200 / 1100 = 18.18%, а не среднее (10 + 100) / 2 = 55%.
	// У рублей и группы «валюта» процентов нет.
	t.Run("группа из двух бумаг", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindBuy, "a", "-1000", "10", day(2026, time.January, 15)),
			at(ledger.KindBuy, "b", "-100", "1", day(2026, time.January, 15)),
		}, map[string]series.Series{
			"a": prices(day(2026, time.January, 15), "100", day(2026, time.March, 10), "110"),
			"b": prices(day(2026, time.January, 15), "100", day(2026, time.March, 10), "200"),
		}, day(2026, time.March, 1), day(2026, time.March, 31))
		a, b := row(t, got, "a"), row(t, got, "b")
		check(t, "a", a.ROI, a.TWR, "10.00", "10.00")
		check(t, "b", b.ROI, b.TWR, "100.00", "100.00")
		g := group(t, got, "share")
		check(t, "группа", g.ROI, g.TWR, "18.18", "18.18")
		rub := row(t, got, "RUB")
		check(t, "рубли", rub.ROI, rub.TWR, "", "")
		cur := group(t, got, "currency")
		check(t, "валюта", cur.ROI, cur.TWR, "", "")
	})

	// Короткая продажа, как у POLY: акций «a» не было, 9 марта продано 4 по 120 (количество −4),
	// 13 марта выкуплено 4 по 125. Прибыль 480 − 500 = −20; ROI = −20 / (0 + 500) = −4%; TWR пустой:
	// стоимость была отрицательной. «b» держится весь март: 10 по 100 → 110, ROI и TWR 10%.
	// Группа: ROI по обеим — (−20 + 100) / (0 + 500 + 1000) = 5.33%; TWR только по «b» — 10%.
	t.Run("короткая продажа", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindBuy, "b", "-1000", "10", day(2026, time.January, 15)),
			at(ledger.KindSell, "a", "480", "4", day(2026, time.March, 9)),
			at(ledger.KindBuy, "a", "-500", "4", day(2026, time.March, 13)),
		}, map[string]series.Series{
			"a": prices(day(2026, time.March, 1), "120", day(2026, time.March, 11), "125"),
			"b": prices(day(2026, time.January, 15), "100", day(2026, time.March, 20), "110"),
		}, day(2026, time.March, 1), day(2026, time.March, 31))
		a, b := row(t, got, "a"), row(t, got, "b")
		check(t, "a", a.ROI, a.TWR, "-4.00", "")
		check(t, "b", b.ROI, b.TWR, "10.00", "10.00")
		g := group(t, got, "share")
		check(t, "группа", g.ROI, g.TWR, "5.33", "10.00")
	})

	// Все бумаги группы с короткой продажей: TWR группы пустой, ROI есть.
	t.Run("группа только из шорта", func(t *testing.T) {
		got := table(t, []ledger.Event{
			at(ledger.KindSell, "a", "480", "4", day(2026, time.March, 9)),
			at(ledger.KindBuy, "a", "-500", "4", day(2026, time.March, 13)),
		}, map[string]series.Series{"a": prices(day(2026, time.March, 1), "120", day(2026, time.March, 11), "125")},
			day(2026, time.March, 1), day(2026, time.March, 31))
		g := group(t, got, "share")
		check(t, "группа", g.ROI, g.TWR, "-4.00", "")
	})
}

// Бумаги нет в каталоге (брокер больше не находит инструмент): имя — из её операций
// (load.Data.OperationNames), тикер пустой. Без имени — ключ, как раньше.
func TestPositionWithoutCatalog(t *testing.T) {
	d := data(&load.Portfolio{Events: []ledger.Event{
		at(ledger.KindBuy, "a", "-1000", "10", day(2026, time.January, 15)),
		at(ledger.KindBuy, "b", "-1000", "10", day(2026, time.January, 15)),
	}}, &load.Market{Prices: map[string]series.Series{
		"a": prices(day(2026, time.January, 15), "100"),
		"b": prices(day(2026, time.January, 15), "100"),
	}}, nil, day(2026, time.March, 31))
	d.OperationNames = map[string]string{"a": "Российские облигации"}
	got, err := positionTable(d, "RUB", day(2026, time.March, 1), []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	rows := make(map[string]Position)
	for _, r := range got.Positions {
		rows[r.Key] = r
	}
	if a := rows["a"]; a.Name != "Российские облигации" || a.Ticker != "" {
		t.Errorf("a: имя %q, тикер %q; want имя из операций, тикер пустой", a.Name, a.Ticker)
	}
	if b := rows["b"]; b.Name != "" || b.Ticker != "b" {
		t.Errorf("b: имя %q, тикер %q; want ключ", b.Name, b.Ticker)
	}
}

// Итоговая строка: ROI = прибыль / (стоимость накануне + пополнения за период); TWR портфеля по ряду
// стоимости с накануне периода. Внесено 1000 и куплено 10 по 100 в январе; 10 марта внесено ещё 1000
// (лежат рублями); 20 марта цена 120. Период — март. Прибыль 200; ROI = 200 / (1000 + 1000) = 10%.
// TWR: до 10 марта 1000, пополнение рост не меняет, 20 марта 2200 / 2000 — 10%.
func TestPortfolioReturns(t *testing.T) {
	events := []ledger.Event{
		at(ledger.KindDeposit, "", "1000", "", day(2026, time.January, 15)),
		at(ledger.KindBuy, "a", "-1000", "10", day(2026, time.January, 15)),
		at(ledger.KindDeposit, "", "1000", "", day(2026, time.March, 10)),
	}
	m := &load.Market{Prices: map[string]series.Series{"a": prices(day(2026, time.January, 15), "100", day(2026, time.March, 20), "120")}}
	got, err := positionTable(data(&load.Portfolio{Events: events}, m, nil, day(2026, time.March, 31)), "RUB", day(2026, time.March, 1), []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalProfit != "200.00" || got.TotalROI != "10.00" || got.TotalTWR != "10.00" {
		t.Errorf("итог: прибыль %s, ROI %q, TWR %q; want 200.00, 10.00, 10.00", got.TotalProfit, got.TotalROI, got.TotalTWR)
	}
}
