package pnl

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// allTime — начало периода в нулевой день: все события внутри периода, накануне — нули.
var allTime time.Time

var msk = time.FixedZone("MSK", 3*60*60)

// event — событие счёта account в рублях в полдень по Москве дня day; asset — акция с uid asset-uid.
func event(account string, kind ledger.OperationKind, asset, amount, qty string, day time.Time) ledger.Event {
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

func march(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }

func price(day time.Time, v string) series.Point {
	return series.Point{Date: day, Value: decimal.RequireFromString(v)}
}

// totals — суммы по позициям периода.
type totals struct{ value, paper, realized, income, profit decimal.Decimal }

func sumOf(p Period) totals {
	var t totals
	for _, pos := range p.Positions {
		t.value = t.value.Add(pos.Value)
		t.paper = t.paper.Add(pos.Paper)
		t.realized = t.realized.Add(pos.Realized)
		t.income = t.income.Add(pos.Income)
		t.profit = t.profit.Add(pos.Profit())
	}
	t.profit = t.profit.Add(p.AccountLevel)
	return t
}

type check struct {
	name string
	got  decimal.Decimal
	want string
}

func verify(t *testing.T, checks []check) {
	t.Helper()
	for _, c := range checks {
		if !c.got.Equal(decimal.RequireFromString(c.want)) {
			t.Errorf("%s = %s, want %s", c.name, c.got, c.want)
		}
	}
}

func TestForValue(t *testing.T) {
	day := march(10)
	prices := func(vals map[string]string) map[string]series.Series {
		result := make(map[string]series.Series)
		for k, v := range vals {
			result[k] = series.Series{price(day, v)}
		}
		return result
	}
	events := []ledger.Event{
		event("acc-1", ledger.KindDeposit, "", "100000", "", march(2)),
		event("acc-1", ledger.KindBuy, "a", "-1000", "10", march(3)),
		event("acc-1", ledger.KindBuy, "b", "-1000", "5", march(4)),
	}
	in := Input{Events: events, Prices: prices(map[string]string{"a": "110", "b": "190"}), Base: "RUB"}

	p, err := For(in, []string{"acc-1"}, allTime, day)
	if err != nil {
		t.Fatal(err)
	}
	// 10 × 110 + 5 × 190 + рубли 100000 − 2000
	verify(t, []check{{"стоимость", sumOf(p).value, "100050"}})

	t.Run("выбран один счёт из двух", func(t *testing.T) {
		// второй счёт: пополнение 50000 и покупка 20 шт. «c» за 4000.
		both := append(slices.Clone(events),
			event("acc-2", ledger.KindDeposit, "", "50000", "", march(2)),
			event("acc-2", ledger.KindBuy, "c", "-4000", "20", march(3)),
		)
		in := Input{Events: both, Prices: prices(map[string]string{"a": "110", "b": "190", "c": "250"}), Base: "RUB"}

		// только первый счёт: те же 100050, позиция «c» и деньги второго счёта не входят.
		p, err := For(in, []string{"acc-1"}, allTime, day)
		if err != nil {
			t.Fatal(err)
		}
		verify(t, []check{{"acc-1", sumOf(p).value, "100050"}})

		// только второй счёт: 20 × 250 + рубли 50000 − 4000 = 51000.
		p, err = For(in, []string{"acc-2"}, allTime, day)
		if err != nil {
			t.Fatal(err)
		}
		verify(t, []check{{"acc-2", sumOf(p).value, "51000"}})
	})

	t.Run("пустой выбор — 0", func(t *testing.T) {
		p, err := For(in, nil, allTime, day)
		if err != nil {
			t.Fatal(err)
		}
		verify(t, []check{{"стоимость", sumOf(p).value, "0"}})
	})

	t.Run("нет цены — ошибка", func(t *testing.T) {
		in := Input{Events: events, Prices: prices(map[string]string{"a": "110"}), Base: "RUB"}
		if _, err := For(in, []string{"acc-1"}, allTime, day); err == nil {
			t.Error("want error")
		}
	})
}

func TestForProfitParts(t *testing.T) {
	day := march(10)
	in := Input{
		Events: []ledger.Event{
			event("acc", ledger.KindDeposit, "", "100000", "", march(2)),
			event("acc", ledger.KindBuy, "a", "-1000", "10", march(3)), // 10 шт. по 100
			event("acc", ledger.KindFee, "a", "-3", "", march(3)),      // комиссия за покупку
			event("acc", ledger.KindSell, "a", "480", "4", march(4)),   // 4 шт. по 120: зафиксировано 480 − 400 = 80
			event("acc", ledger.KindDividend, "a", "60", "", march(5)),
			event("acc", ledger.KindTax, "a", "-8", "", march(5)),           // налог с дивиденда
			event("acc", ledger.KindFee, "", "-50", "", march(5)),           // комиссия за обслуживание, без бумаги
			event("acc", ledger.KindWithdrawal, "", "-20000", "", march(6)), // вывод
		},
		Prices: map[string]series.Series{"a": {price(day, "120")}},
		Base:   "RUB",
	}

	p, err := For(in, []string{"acc"}, allTime, day)
	if err != nil {
		t.Fatal(err)
	}
	s := sumOf(p)
	verify(t, []check{
		// деньги 100000 − 1000 − 3 + 480 + 60 − 8 − 50 − 20000 = 79479; 6 шт. × 120 = 720.
		{"стоимость", s.value, "80199"},
		{"вложено", p.Invested, "80000"},
		// 80 по продаже и комиссия −3.
		{"зафиксировано", s.realized, "77"},
		// 6 шт. стоят 720, куплены по 100 за 600.
		{"бумажная", s.paper, "120"},
		{"выплаты", s.income, "52"},
		{"на уровне счёта", p.AccountLevel, "-50"},
		// 77 + 120 + 52 − 50 = 199 = 80199 − 80000.
		{"прибыль", s.profit, "199"},
	})
}

func TestForAveragePerAccount(t *testing.T) {
	day := march(10)
	// Одна бумага на двух счетах по разной цене: на первом 10 шт. по 100, на втором 10 шт. по 200.
	in := Input{
		Events: []ledger.Event{
			event("acc-1", ledger.KindDeposit, "", "10000", "", march(2)),
			event("acc-1", ledger.KindBuy, "a", "-1000", "10", march(3)),
			event("acc-2", ledger.KindDeposit, "", "10000", "", march(2)),
			event("acc-2", ledger.KindBuy, "a", "-2000", "10", march(3)),
			// на втором продали 5 по 150.
			event("acc-2", ledger.KindSell, "a", "750", "5", march(4)),
		},
		Prices: map[string]series.Series{"a": {price(day, "150")}},
		Base:   "RUB",
	}

	p, err := For(in, []string{"acc-1", "acc-2"}, allTime, day)
	if err != nil {
		t.Fatal(err)
	}
	s := sumOf(p)
	verify(t, []check{
		// по средней второго счёта (200): 750 − 5 × 200 = −250.
		// По общей средней двух счетов (150) вышло бы 0 — так считать нельзя.
		{"зафиксировано", s.realized, "-250"},
		// первый: 10 × 150 − 1000 = 500; второй: 5 × 150 − 5 × 200 = −250.
		{"бумажная", s.paper, "250"},
		// деньги 9000 + 8750 и бумаги 1500 + 750.
		{"стоимость", s.value, "20000"},
		{"вложено", p.Invested, "20000"},
	})
}

func TestForPeriod(t *testing.T) {
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	from, today := date(time.March, 1), date(time.March, 10)
	in := Input{
		Events: []ledger.Event{
			// до периода: внесли 10000, купили 10 шт. по 100.
			event("acc", ledger.KindDeposit, "", "10000", "", date(time.January, 10)),
			event("acc", ledger.KindBuy, "a", "-1000", "10", date(time.January, 10)),
			// в периоде: внесли 5000, продали 5 шт. по 130 — зафиксировано 650 − 5 × 100 = 150.
			event("acc", ledger.KindDeposit, "", "5000", "", date(time.March, 5)),
			event("acc", ledger.KindSell, "a", "650", "5", date(time.March, 5)),
			// в периоде: дивиденд 40, налог с него 5.
			event("acc", ledger.KindDividend, "a", "40", "", date(time.March, 6)),
			event("acc", ledger.KindTax, "a", "-5", "", date(time.March, 6)),
		},
		// накануне периода цена 120, сегодня 140.
		Prices: map[string]series.Series{"a": {
			price(date(time.January, 10), "100"),
			price(date(time.February, 28), "120"),
			price(today, "140"),
		}},
		Base: "RUB",
	}

	p, err := For(in, []string{"acc"}, from, today)
	if err != nil {
		t.Fatal(err)
	}
	s := sumOf(p)
	// накануне: деньги 9000 + 10 × 120 = 10200, вложено 10000, бумажная 1200 − 1000 = 200.
	// сегодня: деньги 9000 + 5000 + 650 + 40 − 5 = 14685, бумаги 5 × 140 = 700 — всего 15385;
	// вложено 15000, зафиксировано 150, бумажная 700 − 500 = 200, выплаты 35.
	verify(t, []check{
		{"стоимость сегодня", s.value, "15385"},
		{"вложено за период", p.Invested, "5000"},
		{"стоимость накануне", p.Start, "10200"},
		// 15385 − 10200 − 5000.
		{"прибыль за период", s.profit, "185"},
		{"зафиксировано за период", s.realized, "150"},
		// бумажная была 200 на 10 шт., стала 200 на 5 шт.: половину прежней бумажной зафиксировали.
		{"бумажная за период", s.paper, "0"},
		{"выплаты за период", s.income, "35"},
	})
}

func TestForTwoAccountsPeriod(t *testing.T) {
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	from, today := date(time.March, 1), date(time.March, 10)
	in := Input{
		Events: []ledger.Event{
			// первый счёт — как в TestForPeriod: прибыль за период 185 (зафикс. 150 + выплаты 35).
			event("acc-1", ledger.KindDeposit, "", "10000", "", date(time.January, 10)),
			event("acc-1", ledger.KindBuy, "a", "-1000", "10", date(time.January, 10)),
			event("acc-1", ledger.KindDeposit, "", "5000", "", date(time.March, 5)),
			event("acc-1", ledger.KindSell, "a", "650", "5", date(time.March, 5)),
			event("acc-1", ledger.KindDividend, "a", "40", "", date(time.March, 6)),
			event("acc-1", ledger.KindTax, "a", "-5", "", date(time.March, 6)),
			// второй счёт: в периоде внесли 2000, купили 10 шт. по 130, комиссия за обслуживание 20.
			event("acc-2", ledger.KindDeposit, "", "2000", "", date(time.March, 3)),
			event("acc-2", ledger.KindBuy, "a", "-1300", "10", date(time.March, 3)),
			event("acc-2", ledger.KindFee, "", "-20", "", date(time.March, 4)),
		},
		Prices: map[string]series.Series{"a": {
			price(date(time.January, 10), "100"),
			price(date(time.February, 28), "120"),
			price(today, "140"),
		}},
		Base: "RUB",
	}

	p, err := For(in, []string{"acc-1", "acc-2"}, from, today)
	if err != nil {
		t.Fatal(err)
	}
	positions := make(map[string]Position)
	for _, pos := range p.Positions {
		positions[pos.Key] = pos
	}
	if len(positions) != 2 {
		t.Fatalf("got %d positions, want 2 (a and RUB): %+v", len(positions), p.Positions)
	}
	a, rub := positions["a"], positions["RUB"]
	verify(t, []check{
		// бумага «a» на двух счетах: 5 + 10 = 15 шт. по 140 = 2100; остаток куплен за 500 + 1300 = 1800.
		{"a: количество", a.Quantity, "15"},
		{"a: стоимость", a.Value, "2100"},
		{"a: остаток", a.Cost, "1800"},
		// прибыль: первый счёт 185 (зафикс. 150 + выплаты 35, бумажная за период 0: на начало 1200 − 1000,
		// в конце 700 − 500), второй — бумажная 1400 − 1300 = 100; всего 100 + 150 + 35 = 285.
		{"a: бумажная", a.Paper, "100"},
		{"a: зафиксировано", a.Realized, "150"},
		{"a: выплаты", a.Income, "35"},
		{"a: прибыль", a.Profit(), "285"},
		// рубли: первый счёт 9000 + 5000 + 650 + 40 − 5 = 14685, второй 2000 − 1300 − 20 = 680.
		{"рубли", rub.Value, "15365"},
		{"рубли: прибыль", rub.Profit(), "0"},
		// комиссия без бумаги; 285 − 20 = 265 — прибыль за период.
		{"на уровне счёта", p.AccountLevel, "-20"},
		{"прибыль за период", sumOf(p).profit, "265"},
	})
	if rub.Kind != ledger.InstrumentCurrency {
		t.Errorf("рубли: вид %q, want currency", rub.Kind)
	}
}

func TestForClearing(t *testing.T) {
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	future := func(kind ledger.OperationKind, amount, qty string, day time.Time) ledger.Event {
		e := event("acc", kind, "", amount, qty, day)
		e.InstrumentUID, e.InstrumentKind = "fut-uid", ledger.InstrumentFutures
		return e
	}
	// фьючерс: маржа +50 до периода и +30 в периоде, закрыт в периоде с комиссией 5.
	in := Input{
		Events: []ledger.Event{
			event("acc", ledger.KindDeposit, "", "1000", "", date(time.January, 10)),
			future(ledger.KindBuy, "0", "1", date(time.January, 10)),
			future(ledger.KindVariationMargin, "50", "", date(time.February, 2)),
			future(ledger.KindVariationMargin, "30", "", date(time.March, 5)),
			future(ledger.KindSell, "0", "1", date(time.March, 6)),
			future(ledger.KindFee, "-5", "", date(time.March, 6)),
		},
		Base: "RUB",
	}
	today := date(time.March, 10)

	checks := []struct {
		name     string
		from     time.Time
		realized string
	}{
		// за период: маржа 30 минус комиссия 5.
		{"период", date(time.March, 1), "25"},
		// за всё время: маржа 50 + 30 минус комиссия 5.
		{"всё время", date(time.January, 10), "75"},
	}
	for _, c := range checks {
		p, err := For(in, []string{"acc"}, c.from, today)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var fut Position
		for _, pos := range p.Positions {
			if pos.Key == "fut-uid" {
				fut = pos
			}
		}
		verify(t, []check{
			{c.name + ": бумажная", fut.Paper, "0"},
			{c.name + ": зафиксировано", fut.Realized, c.realized},
			{c.name + ": выплаты", fut.Income, "0"},
			{c.name + ": прибыль", fut.Profit(), c.realized},
			{c.name + ": зафиксировано всего", sumOf(p).realized, c.realized},
		})
	}
}
