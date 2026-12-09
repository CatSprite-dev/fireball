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

func TestComparisonAndValue(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	start := time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC)
	closing, half, today := start.AddDate(0, 0, 100), start.AddDate(0, 0, 182), start.AddDate(0, 0, 365)
	at := func(account string, kind ledger.OperationKind, asset, amount, qty string, day time.Time) ledger.Event {
		e := ledger.Event{
			AccountID:     account,
			Date:          time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, msk),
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
	pt := func(day time.Time, v string) series.Point {
		return series.Point{Date: day, Value: decimal.RequireFromString(v)}
	}

	cash := map[string]decimal.Decimal{
		// у брокера 605 рублей, у нас 605 — расхождения нет.
		"acc": decimal.RequireFromString("605"),
		// закрытый ИИС: у брокера 0, у нас 820 — брокер не отдал налог при закрытии, расхождение −820.
		"iis": decimal.Zero,
	}
	p := &load.Portfolio{
		Events: []ledger.Event{
			// в первый день внесли 1000 и купили 10 шт. по 100.
			at("acc", ledger.KindDeposit, "", "1000", "", start),
			at("acc", ledger.KindBuy, "a", "-1000", "10", start),
			// через год продали 5 шт. по 121.
			at("acc", ledger.KindSell, "a", "605", "5", today),
			// ИИС: внесли 1000, при закрытии вывели 180 — последняя операция счёта.
			at("iis", ledger.KindDeposit, "", "1000", "", start),
			at("iis", ledger.KindWithdrawal, "", "-180", "", closing),
		},
	}
	m := &load.Market{Prices: map[string]series.Series{
		// цена 100 → 110 через полгода → 121 через год.
		"a": {pt(start, "100"), pt(half, "110"), pt(today, "121")},
	}}
	// индекс начинается только через полгода: 1000 → 1050.
	index := series.Series{pt(half, "1000"), pt(today, "1050")}
	accounts := []string{"acc", "iis"}

	got, err := comparison(data(p, m, cash, today), index, "RUB", accounts, "all")
	if err != nil {
		t.Fatal(err)
	}
	value, err := valueChart(data(p, m, cash, today), "RUB", start, accounts, true)
	if err != nil {
		t.Fatal(err)
	}

	first := func(points []Point) Point { return points[0] }
	last := func(points []Point) Point { return points[len(points)-1] }
	checks := []struct {
		name      string
		got, want Point
	}{
		// обе линии — с первого дня индекса. TWR от поправленной стоимости: ИИС уже закрыт,
		// 1920 − 820 = 1100 → 605 + 605 + 820 − 820 = 1210, +10%.
		{"twr начало", first(got.TWR), Point{half.Format(time.DateOnly), "0.00"}},
		{"twr конец", last(got.TWR), Point{today.Format(time.DateOnly), "10.00"}},
		{"индекс начало", first(got.Index), Point{half.Format(time.DateOnly), "0.00"}},
		{"индекс конец", last(got.Index), Point{today.Format(time.DateOnly), "5.00"}},
		// ряд стоимости с поправкой на расхождение считает pnl.Values (там его тест); здесь — что он дошёл до графика.
		{"стоимость начало", first(value.Points), Point{start.Format(time.DateOnly), "2000.00"}},
		// тень по бумагам с полугода: бумаги 1100 → 1.1 пая индекса.
		{"бумаги начало", first(got.ShadowTrades.Actual), Point{half.Format(time.DateOnly), "1100.00"}},
		{"тень бумаг начало", first(got.ShadowTrades.Shadow), Point{half.Format(time.DateOnly), "1100.00"}},
		// бумаги: 5 × 121. Тень продала паёв на 605: 1.1 × 1050 − 605.
		{"бумаги конец", last(got.ShadowTrades.Actual), Point{today.Format(time.DateOnly), "605.00"}},
		{"тень бумаг конец", last(got.ShadowTrades.Shadow), Point{today.Format(time.DateOnly), "550.00"}},
		// тень по пополнениям с полугода от поправленной стоимости 1100: 1.1 пая индекса.
		{"стоимость тени начало", first(got.ShadowDeposits.Actual), Point{half.Format(time.DateOnly), "1100.00"}},
		{"тень пополнений начало", first(got.ShadowDeposits.Shadow), Point{half.Format(time.DateOnly), "1100.00"}},
		// пополнений после нет: тень 1.1 × 1050 — несуществующие 820 в индекс не вложены.
		{"стоимость тени конец", last(got.ShadowDeposits.Actual), Point{today.Format(time.DateOnly), "1210.00"}},
		{"тень пополнений конец", last(got.ShadowDeposits.Shadow), Point{today.Format(time.DateOnly), "1155.00"}},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, c.got, c.want)
		}
	}

	// разница теней — реальная минус тень на последнюю дату: 605 − 550 и 1210 − 1155.
	if got.ShadowTrades.Diff != "55.00" || got.ShadowDeposits.Diff != "55.00" {
		t.Errorf("разница теней: по бумагам %s, по пополнениям %s, want 55.00", got.ShadowTrades.Diff, got.ShadowDeposits.Diff)
	}

	// последние точки совпадают с карточками: стоимость — с «Стоимостью», разница роста — с «Против индекса».
	card, err := overview(data(p, m, cash, today), "RUB", start, accounts, true)
	if err != nil {
		t.Fatal(err)
	}
	twr, idx := decimal.RequireFromString(last(got.TWR).Value), decimal.RequireFromString(last(got.Index).Value)
	if twr.Sub(idx).StringFixed(2) != got.VsIndex || last(value.Points).Value != card.Value {
		t.Errorf("twr %s, index %s, против индекса %s; стоимость %s, карточка %s", twr, idx, got.VsIndex, last(value.Points).Value, card.Value)
	}
}

// «На начало периода» — стоимость накануне первого дня, как в карточке «Прибыль»: пополнение первого дня
// входит во «Вложено» и не попадает в начало второй раз. Начало + вложено + прибыль = конец.
func TestValueStart(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	at := func(account string, kind ledger.OperationKind, asset, amount, qty string, d int) ledger.Event {
		e := ledger.Event{
			AccountID: account, Date: time.Date(2026, time.March, d, 12, 0, 0, 0, msk), OperationKind: kind,
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentShare
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	pt := func(d int, v string) series.Point {
		return series.Point{Date: day(d), Value: decimal.RequireFromString(v)}
	}
	p := &load.Portfolio{Events: []ledger.Event{
		// до периода: внесли 1000, купили 10 шт. по 100.
		at("acc", ledger.KindDeposit, "", "1000", "", 1),
		at("acc", ledger.KindBuy, "a", "-1000", "10", 1),
		// первый день периода (5 марта): внесли ещё 500.
		at("acc", ledger.KindDeposit, "", "500", "", 5),
		// закрытый ИИС: внесли 1000 до периода, вывели 180 в периоде; у брокера 0 — расхождение −820.
		at("iis", ledger.KindDeposit, "", "1000", "", 1),
		at("iis", ledger.KindWithdrawal, "", "-180", "", 7),
	}}
	m := &load.Market{Prices: map[string]series.Series{"a": {pt(1, "100"), pt(4, "110"), pt(10, "121")}}}
	cash := map[string]decimal.Decimal{"acc": decimal.NewFromInt(500), "iis": decimal.Zero}
	d := data(p, m, cash, day(10))
	accounts := []string{"acc", "iis"}

	for _, c := range []struct {
		name     string
		from     time.Time
		allTime  bool
		start    string
		startDay string
	}{
		// накануне 5 марта: 10 × 110 + 1000 ИИС = 2100, с поправкой −820 — 1280 (как в «Прибыли» не за всё время).
		{"период с пополнением в первый день", day(5), false, "1280.00", "2026-03-04"},
		// за всё время — накануне первой операции ничего не было.
		{"всё время", day(1), true, "0.00", "2026-02-28"},
	} {
		v, err := valueChart(d, "RUB", c.from, accounts, c.allTime)
		if err != nil {
			t.Fatal(err)
		}
		card, err := overview(d, "RUB", c.from, accounts, c.allTime)
		if err != nil {
			t.Fatal(err)
		}
		dec := decimal.RequireFromString
		end := v.Points[len(v.Points)-1].Value
		sum := dec(v.Start).Add(dec(card.Invested)).Add(dec(card.Profit))
		if v.Start != c.start || v.StartDate != c.startDay || !sum.Equal(dec(end)) {
			t.Errorf("%s: начало %s на %s, вложено %s, прибыль %s, конец %s; want начало %s на %s и сумма = конец",
				c.name, v.Start, v.StartDate, card.Invested, card.Profit, end, c.start, c.startDay)
		}
	}
}

// TWR портфеля на карточке «Портфель, TWR» (последняя точка Comparison.TWR) и в «Итого» таблицы бумаг
// за один период совпадают: оба с накануне периода. Период «12М» с 20 января 2025 по 20 января 2026.
// 15 января 2025 внесено 1000 и куплено 10 по 100; 20 января (первый день периода) цена 110;
// 1 июня внесено ещё 1000; 1 сентября цена 121. TWR: 20 января 1100 / 1000 = 1.1, пополнение рост
// не меняет, 1 сентября (1210 + 1000) / (1100 + 1000) = 1.0524; 1.1 × 1.0524 − 1 = 15.76%.
// С первого дня периода, как раньше, рост 20 января пропал бы: 5.24%. Индекс есть и до периода,
// поэтому и его рост — с 19 января, того же дня.
func TestComparisonTWRMatchesTable(t *testing.T) {
	today := day(2026, time.January, 20)
	events := []ledger.Event{
		at(ledger.KindDeposit, "", "1000", "", day(2025, time.January, 15)),
		at(ledger.KindBuy, "a", "-1000", "10", day(2025, time.January, 15)),
		at(ledger.KindDeposit, "", "1000", "", day(2025, time.June, 1)),
	}
	m := &load.Market{Prices: map[string]series.Series{"a": prices(
		day(2025, time.January, 15), "100", day(2025, time.January, 20), "110", day(2025, time.September, 1), "121",
	)}}
	d := data(&load.Portfolio{Events: events}, m, nil, today)
	index := prices(day(2024, time.January, 1), "1000", day(2025, time.January, 19), "1000", day(2026, time.January, 20), "1050")

	cmp, err := comparison(d, index, "RUB", []string{"acc"}, "12m")
	if err != nil {
		t.Fatal(err)
	}
	from, _, err := periodStart("12m", today, events)
	if err != nil {
		t.Fatal(err)
	}
	table, err := positionTable(d, "RUB", from, []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	card := cmp.TWR[len(cmp.TWR)-1].Value
	if card != "15.76" || table.TotalTWR != card {
		t.Errorf("TWR: карточка %s, «Итого» %s; want 15.76 в обоих", card, table.TotalTWR)
	}
	if cmp.TWR[0].Date != "2025-01-19" || cmp.Index[0].Date != "2025-01-19" || cmp.Index[len(cmp.Index)-1].Value != "5.00" {
		t.Errorf("ряды с %s и %s, индекс %s; want оба с 2025-01-19, индекс 5.00", cmp.TWR[0].Date, cmp.Index[0].Date, cmp.Index[len(cmp.Index)-1].Value)
	}
	if cmp.CompareFrom != "" {
		t.Errorf("CompareFrom = %q, want пусто: индекс есть с начала периода", cmp.CompareFrom)
	}
}
