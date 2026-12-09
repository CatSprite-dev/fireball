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

// Тесты таблицы бумаг: строки, тикеры, доли и что итоги сходятся с карточками.
// Сами числа прибыли проверяет pnl. Данных брокера здесь нет (nil): расхождения нет.
func TestPositionTable(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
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
		}
		if qty != "" {
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	from, today := date(time.March, 1), date(time.March, 10)

	p := &load.Portfolio{
		Events: []ledger.Event{
			// первый счёт — как в TestSummarizePeriod: прибыль за период 185 (зафикс. 150 + выплаты 35).
			at("acc-1", ledger.KindDeposit, "", "10000", "", date(time.January, 10)),
			at("acc-1", ledger.KindBuy, "a", "-1000", "10", date(time.January, 10)),
			at("acc-1", ledger.KindDeposit, "", "5000", "", date(time.March, 5)),
			at("acc-1", ledger.KindSell, "a", "650", "5", date(time.March, 5)),
			at("acc-1", ledger.KindDividend, "a", "40", "", date(time.March, 6)),
			at("acc-1", ledger.KindTax, "a", "-5", "", date(time.March, 6)),
			// второй счёт: в периоде внесли 2000, купили 10 шт. по 130, комиссия за обслуживание 20.
			at("acc-2", ledger.KindDeposit, "", "2000", "", date(time.March, 3)),
			at("acc-2", ledger.KindBuy, "a", "-1300", "10", date(time.March, 3)),
			at("acc-2", ledger.KindFee, "", "-20", "", date(time.March, 4)),
		},
	}
	m := &load.Market{Prices: map[string]series.Series{
		"a": {
			{Date: date(time.January, 10), Value: decimal.RequireFromString("100")},
			{Date: date(time.February, 28), Value: decimal.RequireFromString("120")},
			{Date: today, Value: decimal.RequireFromString("140")},
		},
	}}

	// имена, логотип и цвет — из каталога; у «a» логотип скачан, у рублей логотипа нет.
	d := data(p, m, nil, today)
	d.Catalog = map[string]load.CatalogEntry{
		"a":   {Ticker: "AAA", Name: "Акция А", Logo: "RU0009024277.png", Color: "#e31d24"},
		"RUB": {Ticker: "RUB", Name: "Рубли"},
	}
	got, err := positionTable(d, "RUB", from, []string{"acc-1", "acc-2"}, false)
	if err != nil {
		t.Fatal(err)
	}

	rows := make(map[string]Position)
	for _, r := range got.Positions {
		rows[r.Key] = r
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2 (a and RUB): %+v", len(rows), got.Positions)
	}

	// бумага «a» на двух счетах: 5 + 10 = 15 шт. по 140 = 2100; остаток куплен за 500 + 1300 = 1800.
	// прибыль: первый счёт 185 (зафикс. 150 + выплаты 35, бумажная за период 0: на начало 1200 − 1000,
	// в конце 700 − 500), второй — бумажная 1400 − 1300 = 100; всего 100 + 150 + 35 = 285.
	// стоимость всего: 2100 + рубли (14685 + 680) = 17465; доля 2100 / 17465 = 12.02%.
	// проценты за период (новые поля): накануне (28 февраля) 10 шт. по 120 = 1200, покупка 3 марта 1300.
	// ROI = 285 / (1200 + 1300) = 11.40%. TWR по дням: 3 марта 2400 / (1200 + 1300) = 0.96, 5 марта
	// продано на 650: (1800 + 650) / 2400, 6 марта выплаты 35: (1800 + 35) / 1800, 10 марта цена 140:
	// 2100 / 1800; 0.96 × 1.0208 × 1.0194 × 1.1667 − 1 = 16.56%.
	// движение в периоде (новое поле): покупка, продажа, дивиденд и налог в марте.
	// средняя цена: вложено 1800 / 15 шт. = 120; цена — последняя из Market.Prices, 140 на 10 марта.
	want := Position{
		Key: "a", Ticker: "AAA", Name: "Акция А", Logo: "/logos/RU0009024277.png", Color: "#e31d24", Kind: "share",
		Quantity: "15", Average: "120.00", Price: "140.00", Closed: false, Moved: true, Value: "2100.00", Share: "12.02",
		Invested: "1800.00", Paper: "100.00", Realized: "150.00", Income: "35.00", Profit: "285.00",
		ROI: "11.40", TWR: "16.56",
	}
	if rows["a"] != want {
		t.Errorf("a:\n got  %+v\n want %+v", rows["a"], want)
	}

	// цена × количество — стоимость в таблице; средняя цена × количество — «Вложено» (её же показывает карточка).
	a := rows["a"]
	qty := decimal.RequireFromString(a.Quantity)
	if v := decimal.RequireFromString(a.Price).Mul(qty).StringFixed(2); v != a.Value {
		t.Errorf("price × quantity = %s, value %s", v, a.Value)
	}
	if v := decimal.RequireFromString(a.Average).Mul(qty).StringFixed(2); v != a.Invested {
		t.Errorf("average × quantity = %s, invested %s", v, a.Invested)
	}

	// рубли: первый счёт 9000 + 5000 + 650 + 40 − 5 = 14685, второй 2000 − 1300 − 20 = 680.
	rub := rows["RUB"]
	// средней цены и цены у валюты нет: они только у бумаг.
	if rub.Name != "Рубли" || rub.Logo != "" || rub.Kind != "currency" || rub.Value != "15365.00" || rub.Share != "87.98" || rub.Profit != "0.00" ||
		rub.Average != "" || rub.Price != "" {
		t.Errorf("RUB: %+v", rub)
	}

	// комиссия без бумаги; 285 − 20 = 265 — это и есть прибыль за период в карточке.
	if got.AccountLevel != "-20.00" {
		t.Errorf("account level = %s, want -20.00", got.AccountLevel)
	}
	// итоги частей: бумажная 100, зафиксировано 150, выплаты 35; с уровнем счёта — прибыль 265.
	if got.TotalPaper != "100.00" || got.TotalRealized != "150.00" || got.TotalIncome != "35.00" || got.TotalProfit != "265.00" {
		t.Errorf("totals: paper %s, realized %s, income %s, profit %s", got.TotalPaper, got.TotalRealized, got.TotalIncome, got.TotalProfit)
	}
	// итог «Зафиксировано» — то же, что «Зафиксированная» в карточке.
	card, err := overview(data(p, m, nil, today), "RUB", from, []string{"acc-1", "acc-2"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if card.Realized != got.TotalRealized || card.Paper != got.TotalPaper || card.Income != got.TotalIncome {
		t.Errorf("card parts %s / %s / %s, table %s / %s / %s", card.Paper, card.Realized, card.Income, got.TotalPaper, got.TotalRealized, got.TotalIncome)
	}
	if card.Profit != got.TotalProfit {
		t.Errorf("card profit %s, table %s", card.Profit, got.TotalProfit)
	}
}

func TestPositionTableClearing(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	at := func(kind ledger.OperationKind, amount, qty string, day time.Time) ledger.Event {
		e := ledger.Event{
			AccountID:      "acc",
			Date:           time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, msk),
			OperationKind:  kind,
			Amount:         money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			InstrumentUID:  "fut-uid",
			InstrumentKind: ledger.InstrumentFutures,
		}
		if qty != "" {
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	deposit := at(ledger.KindDeposit, "1000", "", date(time.January, 10))
	deposit.InstrumentUID, deposit.InstrumentKind = "", ""
	// фьючерс: маржа +50 до периода и +30 в периоде, закрыт в периоде с комиссией 5.
	p := &load.Portfolio{Events: []ledger.Event{
		deposit,
		at(ledger.KindBuy, "0", "1", date(time.January, 10)),
		at(ledger.KindVariationMargin, "50", "", date(time.February, 2)),
		at(ledger.KindVariationMargin, "30", "", date(time.March, 5)),
		at(ledger.KindSell, "0", "1", date(time.March, 6)),
		at(ledger.KindFee, "-5", "", date(time.March, 6)),
	}}
	m := &load.Market{}
	today := date(time.March, 10)

	checks := []struct {
		name     string
		from     time.Time
		allTime  bool
		realized string
	}{
		// за период: маржа 30 минус комиссия 5.
		{"период", date(time.March, 1), false, "25.00"},
		// за всё время: маржа 50 + 30 минус комиссия 5.
		{"всё время", date(time.January, 10), true, "75.00"},
	}
	for _, c := range checks {
		table, err := positionTable(data(p, m, nil, today), "RUB", c.from, []string{"acc"}, c.allTime)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var fut Position
		for _, r := range table.Positions {
			if r.Key == "fut-uid" {
				fut = r
			}
		}
		if fut.Paper != "0.00" || fut.Realized != c.realized || fut.Income != "0.00" || fut.Profit != c.realized {
			t.Errorf("%s: fut %+v, want realized = profit = %s", c.name, fut, c.realized)
		}
		card, err := overview(data(p, m, nil, today), "RUB", c.from, []string{"acc"}, c.allTime)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if card.Realized != c.realized || table.TotalRealized != card.Realized {
			t.Errorf("%s: card realized %s, table %s, want %s", c.name, card.Realized, table.TotalRealized, c.realized)
		}
	}
}

func TestProfitFromRoundedParts(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	date := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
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
	// комиссия без бумаги −3375.006 показывается как −3375.01, возврат комиссии по бумаге 0.004 — как 0.00.
	// Точная прибыль −3375.002 округлилась бы до −3375.00 и разошлась бы с видимыми частями на копейку.
	p := &load.Portfolio{Events: []ledger.Event{
		at(ledger.KindDeposit, "", "5000", "", date(2)),
		at(ledger.KindBuy, "a", "-100", "1", date(2)),
		at(ledger.KindFee, "a", "0.004", "", date(3)),
		at(ledger.KindFee, "", "-3375.006", "", date(4)),
	}}
	m := &load.Market{Prices: map[string]series.Series{"a": {{Date: date(2), Value: decimal.RequireFromString("100")}}}}

	table, err := positionTable(data(p, m, nil, date(10)), "RUB", date(1), []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if table.AccountLevel != "-3375.01" || table.TotalRealized != "0.00" || table.TotalProfit != "-3375.01" {
		t.Errorf("table: account level %s, realized %s, profit %s; want -3375.01, 0.00, -3375.01", table.AccountLevel, table.TotalRealized, table.TotalProfit)
	}
	card, err := overview(data(p, m, nil, date(10)), "RUB", date(1), []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if card.Profit != table.TotalProfit {
		t.Errorf("card profit %s, table %s", card.Profit, table.TotalProfit)
	}
}

func TestPositionTableClosedProfit(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	date := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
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
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	from, today := date(1), date(10)
	m := &load.Market{Prices: map[string]series.Series{
		"a": {{Date: date(2), Value: decimal.RequireFromString("100")}},
		"b": {{Date: date(2), Value: decimal.RequireFromString("100")}},
	}}

	// «b» купили по 100 и продали по 130 — закрыта с прибылью 30. «a» купили и держим — не закрыта.
	p := &load.Portfolio{Events: []ledger.Event{
		at(ledger.KindDeposit, "", "1000", "", date(2)),
		at(ledger.KindBuy, "a", "-100", "1", date(2)),
		at(ledger.KindBuy, "b", "-100", "1", date(3)),
		at(ledger.KindSell, "b", "130", "1", date(4)),
	}}
	got, err := positionTable(data(p, m, nil, today), "RUB", from, []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.ClosedProfit != "30.00" {
		t.Errorf("closed profit = %q, want 30.00", got.ClosedProfit)
	}
	// у закрытой «b» средней цены и цены нет, у «a» есть.
	for _, row := range got.Positions {
		if row.Key == "b" && (row.Average != "" || row.Price != "") {
			t.Errorf("closed b: average %q, price %q, want empty", row.Average, row.Price)
		}
		if row.Key == "a" && (row.Average != "100.00" || row.Price != "100.00") {
			t.Errorf("a: average %q, price %q, want 100.00", row.Average, row.Price)
		}
	}

	// без закрытых позиций — пусто.
	p.Events = p.Events[:2]
	got, err = positionTable(data(p, m, nil, today), "RUB", from, []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.ClosedProfit != "" {
		t.Errorf("closed profit = %q, want empty", got.ClosedProfit)
	}
}

// Признак движения в периоде (для «Закрытых позиций») и «Вложено» группы и таблицы.
func TestPositionTableMovedAndInvested(t *testing.T) {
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
	jan, from, today := date(time.January, 10), date(time.March, 1), date(time.March, 10)

	p := &load.Portfolio{Events: []ledger.Event{
		at(ledger.KindDeposit, "", "10000", "", jan),
		// «a» держим с января, в периоде ничего: открыта, без движения. Куплена за 100,555.
		at(ledger.KindBuy, "a", "-100.555", "1", jan),
		// «b» продана в феврале, до периода: закрыта, без движения.
		at(ledger.KindBuy, "b", "-100", "1", jan),
		at(ledger.KindSell, "b", "110", "1", date(time.February, 20)),
		// «c» продана в периоде: закрыта, с движением, зафиксировано 120 − 100 = 20.
		at(ledger.KindBuy, "c", "-100", "1", jan),
		at(ledger.KindSell, "c", "120", "1", date(time.March, 4)),
		// «d» продана в феврале, а дивиденд пришёл в периоде: закрыта, с движением, выплаты 10.
		at(ledger.KindBuy, "d", "-100", "1", jan),
		at(ledger.KindSell, "d", "110", "1", date(time.February, 20)),
		at(ledger.KindDividend, "d", "10", "", date(time.March, 5)),
		// «e» куплена в периоде за 200,335: открыта, с движением.
		at(ledger.KindBuy, "e", "-200.335", "1", date(time.March, 3)),
	}}
	price := func(v string) series.Series {
		return series.Series{{Date: jan, Value: decimal.RequireFromString(v)}}
	}
	m := &load.Market{Prices: map[string]series.Series{"a": price("100"), "b": price("100"), "c": price("100"), "d": price("100"), "e": price("200")}}

	got, err := positionTable(data(p, m, nil, today), "RUB", from, []string{"acc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	rows := make(map[string]Position)
	for _, r := range got.Positions {
		rows[r.Key] = r
	}
	checks := []struct {
		key           string
		closed, moved bool
	}{
		{"a", false, false},
		{"b", true, false},
		{"c", true, true},
		{"d", true, true},
		{"e", false, true},
	}
	for _, c := range checks {
		if r := rows[c.key]; r.Closed != c.closed || r.Moved != c.moved {
			t.Errorf("%s: closed %v, moved %v; want %v, %v", c.key, r.Closed, r.Moved, c.closed, c.moved)
		}
	}
	// прибыль закрытых с движением: «c» 20 + «d» 10.
	if got.ClosedProfit != "30.00" {
		t.Errorf("closed profit = %q, want 30.00", got.ClosedProfit)
	}

	// «Вложено» акций — сумма строк, каждая округлена: 100,56 + 200,34 = 300,90 (без округления строк
	// было бы 300,89 — на копейку меньше суммы, которую видно). У закрытых остатка нет, вложено 0.
	var shares GroupTotal
	for _, g := range got.Groups {
		if g.Kind == "share" {
			shares = g
		}
	}
	if rows["a"].Invested != "100.56" || rows["e"].Invested != "200.34" || shares.Invested != "300.90" {
		t.Errorf("вложено: a %s, e %s, акции %s; want 100.56, 200.34, 300.90", rows["a"].Invested, rows["e"].Invested, shares.Invested)
	}
	// всего: акции 300,90 + рубли 10000 − 100,555 − 300 + 220 + 120 + 10 − 200,335 = 9749,11 → 10050,01.
	if rows["RUB"].Invested != "9749.11" || got.TotalInvested != "10050.01" {
		t.Errorf("вложено: рубли %s, всего %s; want 9749.11, 10050.01", rows["RUB"].Invested, got.TotalInvested)
	}
}

func TestUnexplainedInCardsAndTable(t *testing.T) {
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
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	p := &load.Portfolio{Events: []ledger.Event{
		// 10 января внесли 10000 и купили 10 шт. по 100; 5 марта внесли ещё 1000. Рублей у нас 10000.
		at(ledger.KindDeposit, "", "10000", "", date(time.January, 10)),
		at(ledger.KindBuy, "a", "-1000", "10", date(time.January, 10)),
		at(ledger.KindDeposit, "", "1000", "", date(time.March, 5)),
	}}
	m := &load.Market{Prices: map[string]series.Series{
		"a": {
			{Date: date(time.January, 10), Value: decimal.RequireFromString("100")},
			{Date: date(time.February, 28), Value: decimal.RequireFromString("120")},
			{Date: date(time.March, 10), Value: decimal.RequireFromString("140")},
		},
	}}
	today := date(time.March, 10)
	accounts := []string{"acc"}
	broker := func(rubles string) *load.Data {
		return data(p, m, map[string]decimal.Decimal{"acc": decimal.RequireFromString(rubles)}, today)
	}

	// у брокера на 100 рублей меньше: он не отдал в API операцию на 100 (например, налог).
	withGap := broker("9900")

	t.Run("всё время", func(t *testing.T) {
		from := date(time.January, 10)
		card, err := overview(withGap, "RUB", from, accounts, true)
		if err != nil {
			t.Fatal(err)
		}
		table, err := positionTable(withGap, "RUB", from, accounts, true)
		if err != nil {
			t.Fatal(err)
		}

		// наша стоимость 10000 + 10 × 140 = 11400, с расхождением 11300 — как у брокера.
		// прибыль 11300 − вложено 11000 = 300 (наша 400 минус расхождение 100).
		if card.Value != "11300.00" || card.Profit != "300.00" {
			t.Errorf("card: value %s, profit %s; want 11300.00, 300.00", card.Value, card.Profit)
		}
		if table.Unexplained != "-100.00" || table.UnexplainedProfit != "-100.00" {
			t.Errorf("unexplained = %q / %q, want -100.00 in both", table.Unexplained, table.UnexplainedProfit)
		}
		if table.TotalProfit != card.Profit || table.TotalValue != card.Value {
			t.Errorf("table totals %s / %s, card %s / %s", table.TotalValue, table.TotalProfit, card.Value, card.Profit)
		}

		// группы: акции — 1400 и прибыль 400 (вся бумажная), валюта — рубли 10000 без прибыли.
		// проценты (новые поля): у акций куплено на 1000, стало 1400, других денег не было — ROI и TWR 40%;
		// у валюты процентов нет. «Вложено» (новое поле): акции куплены за 1000, у рублей — сами рубли.
		groups := make(map[string]GroupTotal)
		for _, g := range table.Groups {
			groups[g.Kind] = g
		}
		if groups["share"] != (GroupTotal{Kind: "share", Value: "1400.00", Invested: "1000.00", Paper: "400.00", Realized: "0.00", Income: "0.00", Profit: "400.00", ROI: "40.00", TWR: "40.00"}) ||
			groups["currency"] != (GroupTotal{Kind: "currency", Value: "10000.00", Invested: "10000.00", Paper: "0.00", Realized: "0.00", Income: "0.00", Profit: "0.00"}) {
			t.Errorf("groups = %+v", table.Groups)
		}
	})

	t.Run("период внутри — расхождение не задевает прибыль", func(t *testing.T) {
		from := date(time.March, 1)
		card, err := overview(withGap, "RUB", from, accounts, false)
		if err != nil {
			t.Fatal(err)
		}
		clean, err := overview(broker("10000"), "RUB", from, accounts, false)
		if err != nil {
			t.Fatal(err)
		}
		table, err := positionTable(withGap, "RUB", from, accounts, false)
		if err != nil {
			t.Fatal(err)
		}

		// накануне 9000 + 10 × 120 = 10200, сегодня 11400, вложено 1000: прибыль 200 — с расхождением и без.
		if card.Profit != "200.00" || clean.Profit != "200.00" {
			t.Errorf("profit with gap %s, without %s; want 200.00 both", card.Profit, clean.Profit)
		}
		// стоимость в карточке всё равно как у брокера.
		if card.Value != "11300.00" {
			t.Errorf("card value = %s, want 11300.00", card.Value)
		}
		// строка расхождения есть: в стоимости −100, в прибыли пусто; итоги — как в карточках.
		if table.Unexplained != "-100.00" || table.UnexplainedProfit != "" {
			t.Errorf("unexplained = %q / %q, want -100.00 and empty", table.Unexplained, table.UnexplainedProfit)
		}
		if table.TotalValue != card.Value || table.TotalProfit != card.Profit {
			t.Errorf("table totals %s / %s, card %s / %s", table.TotalValue, table.TotalProfit, card.Value, card.Profit)
		}
	})
}
