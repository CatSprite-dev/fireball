package ui

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

func TestMetricsAndComparison(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	start := time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC)
	half, today := start.AddDate(0, 0, 182), start.AddDate(0, 0, 365)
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
	pt := func(day time.Time, v string) series.Point {
		return series.Point{Date: day, Value: decimal.RequireFromString(v)}
	}

	p := &load.Portfolio{Events: []ledger.Event{
		// в первый день внесли 1000 и купили 10 шт. по 100.
		at(ledger.KindDeposit, "", "1000", "", start),
		at(ledger.KindBuy, "a", "-1000", "10", start),
		// через год — ещё 1100 деньгами.
		at(ledger.KindDeposit, "", "1100", "", today),
	}}
	m := &load.Market{Prices: map[string]series.Series{
		// цена 100 → 110 через полгода → 121 через год.
		"a": {pt(start, "100"), pt(half, "110"), pt(today, "121")},
	}}
	// индекс начинается только через полгода: 1000 → 1100.
	index := series.Series{pt(half, "1000"), pt(today, "1100")}

	d := data(p, m, nil, today)
	got, err := indicators(d, "RUB", []string{"acc"}, "all")
	if err != nil {
		t.Fatal(err)
	}
	want := Metrics{
		// −1000 в начале, −1100 и +2310 через год: 1000 × (1 + r) = 1210, r = 21%.
		MWR: "21.00",
		// комиссий и налогов нет; TWR только рос — просадки нет.
		Fees: "0.00", TradeFees: "0.00", AccountFees: "0.00",
		Taxes: "0.00", IncomeTaxes: "0.00", OtherTaxes: "0.00",
		Drawdown:  "0.00",
		TWRAnnual: "15.50",
	}
	if got != want {
		t.Errorf("показатели:\n got  %+v\nwant %+v", got, want)
	}

	cmp, err := comparison(d, index, "RUB", []string{"acc"}, "all")
	if err != nil {
		t.Fatal(err)
	}
	// сравнение — с первого дня индекса, через полгода: TWR с полугода +5% против индекса +10%;
	// за полгода +10%, в последний день (1210 + 1100) / (1100 + 1100) = +5%.
	lastIndex := cmp.Index[len(cmp.Index)-1].Value
	if cmp.From != start.Format(time.DateOnly) || cmp.CompareFrom != half.Format(time.DateOnly) || cmp.VsIndex != "-5.00" || lastIndex != "10.00" {
		t.Errorf("сравнение: с %s (сравнение с %s), против индекса %s, индекс %s", cmp.From, cmp.CompareFrom, cmp.VsIndex, lastIndex)
	}
}

func TestPeriodStart(t *testing.T) {
	today := time.Date(2026, time.November, 21, 0, 0, 0, 0, time.UTC)
	first := ledger.Event{Date: time.Date(2020, time.March, 16, 10, 0, 0, 0, time.UTC)}

	checks := []struct {
		period  string
		want    time.Time
		allTime bool
	}{
		{"7d", time.Date(2026, time.November, 14, 0, 0, 0, 0, time.UTC), false},
		{"1m", time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC), false},
		{"ytd", time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), false},
		{"12m", time.Date(2025, time.November, 21, 0, 0, 0, 0, time.UTC), false},
		{"5y", time.Date(2021, time.November, 21, 0, 0, 0, 0, time.UTC), false},
		{"all", time.Date(2020, time.March, 16, 0, 0, 0, 0, time.UTC), true},
	}
	for _, c := range checks {
		got, allTime, err := periodStart(c.period, today, []ledger.Event{first})
		if err != nil || !got.Equal(c.want) || allTime != c.allTime {
			t.Errorf("%s: got %s %v %v, want %s %v", c.period, got.Format(time.DateOnly), allTime, err, c.want.Format(time.DateOnly), c.allTime)
		}
	}
	// 1 января «С начала года» — один день, сегодня.
	newYear := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	if got, _, err := periodStart("ytd", newYear, nil); err != nil || !got.Equal(newYear) {
		t.Errorf("ytd on January 1: got %s %v", got.Format(time.DateOnly), err)
	}
	if _, _, err := periodStart("2w", today, nil); err == nil {
		t.Error("unknown period: want error")
	}
}

func TestIndexChoice(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC)
	half, today := start.AddDate(0, 0, 182), start.AddDate(0, 0, 365)
	pt := func(day time.Time, v string) series.Point {
		return series.Point{Date: day, Value: decimal.RequireFromString(v)}
	}
	deposit := ledger.Event{
		AccountID: "acc", Date: start.Add(9 * time.Hour), OperationKind: ledger.KindDeposit,
		Amount:     money.Money{Amount: decimal.NewFromInt(1000), Currency: "RUB"},
		BaseAmount: money.Money{Amount: decimal.NewFromInt(1000), Currency: "RUB"},
	}
	d := data(&load.Portfolio{Events: []ledger.Event{deposit}}, &load.Market{}, nil, today)
	d.Indexes = map[string]series.Series{
		// MCFTR начинается только через полгода: 1000 → 1100.
		"MCFTR": {pt(half, "1000"), pt(today, "1100")},
		// денежный рынок есть с начала периода: 1000 → 1160.
		"RUSFARIND": {pt(start, "1000"), pt(today, "1160")},
	}
	s := NewPortfolioService(nil, nil, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.data.Store(d)

	checks := []struct {
		index, growth, compareFrom string
	}{
		{"MCFTR", "10.00", half.Format(time.DateOnly)},
		{"RUSFARIND", "16.00", ""},
	}
	for _, c := range checks {
		cmp, err := s.Comparison(ctx, []string{"acc"}, "all", c.index)
		if err != nil {
			t.Fatalf("%s: %v", c.index, err)
		}
		last := cmp.Index[len(cmp.Index)-1]
		if cmp.CompareFrom != c.compareFrom || last.Value != c.growth {
			t.Errorf("%s: индекс %s с %q; want %s с %q", c.index, last.Value, cmp.CompareFrom, c.growth, c.compareFrom)
		}
	}
	if _, err := s.Comparison(ctx, []string{"acc"}, "all", "SPXTR"); err == nil {
		t.Error("неизвестный индекс: want error")
	}

	// индексов у брокера нет вовсе: ломается только сравнение, стоимость и показатели считаются.
	d.Indexes = nil
	if _, err := s.Comparison(ctx, []string{"acc"}, "all", "MCFTR"); err == nil {
		t.Error("без индексов: сравнение без ошибки")
	}
	if v, err := s.Value(ctx, []string{"acc"}, "all"); err != nil || len(v.Points) == 0 {
		t.Errorf("без индексов: стоимость %+v, %v", v, err)
	}
	if _, err := s.Metrics(ctx, []string{"acc"}, "all"); err != nil {
		t.Errorf("без индексов: показатели %v", err)
	}
}

func TestMetricsCostsAndDrawdown(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	at := func(kind ledger.OperationKind, asset, amount, qty string, d int) ledger.Event {
		e := ledger.Event{
			AccountID: "acc", Date: time.Date(2026, time.March, d, 12, 0, 0, 0, msk), OperationKind: kind,
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentShare
		}
		if qty != "" {
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	pt := func(d int, v string) series.Point {
		return series.Point{Date: day(d), Value: decimal.RequireFromString(v)}
	}

	p := &load.Portfolio{Events: []ledger.Event{
		at(ledger.KindDeposit, "", "2000", "", 1),
		// покупка 2000 и комиссия за неё 1, обслуживание 99.
		at(ledger.KindBuy, "a", "-2000", "20", 1),
		at(ledger.KindFee, "a", "-1", "", 1),
		at(ledger.KindFee, "", "-99", "", 2),
		// дивиденд 100 и налог с него 13; НДФЛ 50.
		at(ledger.KindDividend, "a", "100", "", 3),
		at(ledger.KindTax, "a", "-13", "", 3),
		at(ledger.KindTax, "", "-50", "", 4),
	}}
	// цена 100 → 125 → 100 → 130: просадка с 2 по 3 марта, восстановилась 4-го.
	m := &load.Market{Prices: map[string]series.Series{"a": {pt(1, "100"), pt(2, "125"), pt(3, "100"), pt(4, "130")}}}
	d := data(p, m, nil, day(4))
	// MCFTR есть только с 3 марта, денежный рынок — с 1-го: сравнение с MCFTR начнётся позже,
	// а просадка — всегда с начала периода и от индекса не зависит.
	d.Indexes = map[string]series.Series{
		"MCFTR":     {pt(3, "1000"), pt(4, "1000")},
		"RUSFARIND": {pt(1, "1000"), pt(4, "1001")},
	}

	got, err := indicators(d, "RUB", []string{"acc"}, "all")
	if err != nil {
		t.Fatal(err)
	}
	if got.Fees != "-100.00" || got.TradeFees != "-1.00" || got.AccountFees != "-99.00" ||
		got.Taxes != "-63.00" || got.IncomeTaxes != "-13.00" || got.OtherTaxes != "-50.00" {
		t.Errorf("комиссии и налоги: %+v", got)
	}
	if got.DrawdownPeak != "2026-03-02" || got.DrawdownTrough != "2026-03-03" || got.DrawdownRecovered != "2026-03-04" ||
		!strings.HasPrefix(got.Drawdown, "-") {
		t.Errorf("просадка: %s с %s по %s, восстановилась %s", got.Drawdown, got.DrawdownPeak, got.DrawdownTrough, got.DrawdownRecovered)
	}
	// период 4 дня — короче года: Калмара нет, хотя просадка есть.
	if got.Calmar != "" || got.TWRAnnual != "" {
		t.Errorf("Калмар за 4 дня: %q (%q %% в год), want пусто", got.Calmar, got.TWRAnnual)
	}
	if cmp, err := comparison(d, d.Indexes["MCFTR"], "RUB", []string{"acc"}, "all"); err != nil || cmp.CompareFrom != "2026-03-03" {
		t.Errorf("сравнение с MCFTR — с %q, %v; want 2026-03-03", cmp.CompareFrom, err)
	}
}

// Налоги для TWR и MWR — уход денег, как вывод: доходность до налогов, как у MCFTR.
func TestTaxesAreWithdrawals(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	day := func(m time.Month, d int) time.Time { return time.Date(2025, m, d, 0, 0, 0, 0, time.UTC) }
	at := func(kind ledger.OperationKind, asset, amount, qty string, when time.Time) ledger.Event {
		e := ledger.Event{
			AccountID: "acc", Date: when, OperationKind: kind,
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentETF
		}
		if qty != "" {
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	flat := func(price string, from, to time.Time) series.Series {
		var s series.Series
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			s = append(s, series.Point{Date: d, Value: decimal.RequireFromString(price)})
		}
		return s
	}

	t.Run("копилка 13.01.2025", func(t *testing.T) {
		// Как на живом счёте: 11.01 на счёте 287,64 (фонд 125,91 и рубли); 13.01 в 00:00:01 по Москве —
		// корректировка налога −67, вечером пополнение 85,02. Цена фонда не менялась — падения быть не должно.
		// Раньше было −17,98 %: 305,66 / (287,64 + 85,02).
		p := &load.Portfolio{Events: []ledger.Event{
			at(ledger.KindDeposit, "", "287.64", "", time.Date(2025, time.January, 11, 14, 0, 0, 0, msk)),
			at(ledger.KindBuy, "fund", "-125.91", "1", time.Date(2025, time.January, 11, 14, 20, 0, 0, msk)),
			at(ledger.KindTax, "", "-67", "", time.Date(2025, time.January, 13, 0, 0, 1, 0, msk)),
			at(ledger.KindDeposit, "", "85.02", "", time.Date(2025, time.January, 13, 20, 58, 0, 0, msk)),
		}}
		today := day(time.January, 14)
		m := &load.Market{Prices: map[string]series.Series{"fund": flat("125.91", day(time.January, 11), today)}}
		d := data(p, m, nil, today)
		cmp, err := comparison(d, flat("1000", day(time.January, 11), today), "RUB", []string{"acc"}, "all")
		if err != nil {
			t.Fatal(err)
		}
		for _, pt := range cmp.TWR {
			if pt.Value != "0.00" {
				t.Errorf("TWR на %s = %s %%, want 0.00", pt.Date, pt.Value)
			}
		}
		got, err := indicators(d, "RUB", []string{"acc"}, "all")
		if err != nil {
			t.Fatal(err)
		}
		if got.Drawdown != "0.00" {
			t.Errorf("просадка %s %%, want 0.00", got.Drawdown)
		}
		// прибыль по-прежнему уменьшена налогом: −67.
		card, err := overview(d, "RUB", day(time.January, 11), []string{"acc"}, true)
		if err != nil || card.Profit != "-67.00" {
			t.Errorf("прибыль %s, %v; want -67.00", card.Profit, err)
		}
	})

	t.Run("дивиденд с налогом — как брутто", func(t *testing.T) {
		// 10 паёв по 100 весь год; 1 июля дивиденд 100. С налогом 13 TWR и «Призрак сделок» те же, что без налога:
		// налог — уход денег, а не потеря портфеля. MWR с налогом — ровно как с выводом тех же 13 в тот же
		// момент (не как без налога: MWR учитывает, когда деньги ушли, и 13, «возвращённые» в июле,
		// дают чуть больше, чем те же 13 в конце года).
		events := func(kind ledger.OperationKind) *load.Portfolio {
			list := []ledger.Event{
				at(ledger.KindDeposit, "", "1000", "", time.Date(2025, time.January, 10, 10, 0, 0, 0, msk)),
				at(ledger.KindBuy, "fund", "-1000", "10", time.Date(2025, time.January, 10, 11, 0, 0, 0, msk)),
				at(ledger.KindDividend, "fund", "100", "", time.Date(2025, time.July, 1, 12, 0, 0, 0, msk)),
			}
			switch kind {
			case ledger.KindTax:
				list = append(list, at(ledger.KindTax, "fund", "-13", "", time.Date(2025, time.July, 1, 12, 0, 0, 0, msk)))
			case ledger.KindWithdrawal:
				list = append(list, at(ledger.KindWithdrawal, "", "-13", "", time.Date(2025, time.July, 1, 12, 0, 0, 0, msk)))
			}
			return &load.Portfolio{Events: list}
		}
		// до 10 января 2026, ровно год: MWR годовых считается только на отрезке от года, а с 10 января
		// по 31 декабря (355 дней) он пустой, и сравнение «с налогом = с выводом» прошло бы на пустых строках.
		today := time.Date(2026, time.January, 10, 0, 0, 0, 0, time.UTC)
		m := &load.Market{Prices: map[string]series.Series{"fund": flat("100", day(time.January, 10), today)}}
		index := flat("1000", day(time.January, 10), today)
		run := func(kind ledger.OperationKind) (string, string, string) {
			t.Helper()
			d := data(events(kind), m, nil, today)
			cmp, err := comparison(d, index, "RUB", []string{"acc"}, "all")
			if err != nil {
				t.Fatal(err)
			}
			got, err := indicators(d, "RUB", []string{"acc"}, "all")
			if err != nil {
				t.Fatal(err)
			}
			return cmp.TWR[len(cmp.TWR)-1].Value, got.MWR, cmp.ShadowTrades.Diff
		}
		grossTWR, _, grossShadow := run("")
		taxTWR, taxMWR, taxShadow := run(ledger.KindTax)
		outTWR, outMWR, _ := run(ledger.KindWithdrawal)
		// брутто: 1000 → 1100, +10 %.
		if grossTWR != "10.00" || taxTWR != grossTWR || taxTWR != outTWR || taxMWR == "" || taxMWR != outMWR {
			t.Errorf("TWR: без налога %s, с налогом %s, с выводом %s; MWR: с налогом %s, с выводом %s", grossTWR, taxTWR, outTWR, taxMWR, outMWR)
		}
		// «Призрак сделок»: тень продаёт индекс на дивиденд до налога — дельта как без налога.
		// Бумаги 1000, тень после продажи на 100 при плоском индексе 900: дельта 100.
		if grossShadow != "100.00" || taxShadow != grossShadow {
			t.Errorf("дельта призрака сделок: без налога %s, с налогом %s; want 100.00", grossShadow, taxShadow)
		}
	})
}

// Калмар в «Других показателях»: 2 года, цена 100 → 125 → 100 → 121 — TWR +21 % за 2 года (10 % в год)
// при просадке 20 %: 0,50.
func TestMetricsCalmar(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	start := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	at := func(kind ledger.OperationKind, asset, amount, qty string) ledger.Event {
		e := ledger.Event{
			AccountID: "acc", Date: time.Date(2024, time.January, 1, 12, 0, 0, 0, msk), OperationKind: kind,
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentShare
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	pt := func(days int, v string) series.Point {
		return series.Point{Date: start.AddDate(0, 0, days), Value: decimal.RequireFromString(v)}
	}
	p := &load.Portfolio{Events: []ledger.Event{at(ledger.KindDeposit, "", "1000", ""), at(ledger.KindBuy, "a", "-1000", "10")}}
	m := &load.Market{Prices: map[string]series.Series{"a": {pt(0, "100"), pt(243, "125"), pt(486, "100"), pt(730, "121")}}}

	got, err := indicators(data(p, m, nil, start.AddDate(0, 0, 730)), "RUB", []string{"acc"}, "all")
	if err != nil {
		t.Fatal(err)
	}
	if got.Calmar != "0.50" || got.TWRAnnual != "10.00" || got.Drawdown != "-20.00" {
		t.Errorf("Калмар %s (%s %% в год, просадка %s %%), want 0.50 (10.00, -20.00)", got.Calmar, got.TWRAnnual, got.Drawdown)
	}
}

// Калмар по дням с первой операции: счёт открыт через 3 года после начала периода «5 лет» —
// годовые по 2 годам (как в TestMetricsCalmar: +21 % за 2 года, 10 % в год, просадка 20 % — 0,50),
// а не по 5 (1,21^(1/5) − 1 ≈ 3,9 % в год — было бы 0,19).
func TestMetricsCalmarActiveDays(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	today := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	first := today.AddDate(0, 0, -730) // начало «5 лет» — today − 5 лет, первая операция на 3 года позже
	at := func(kind ledger.OperationKind, asset, amount, qty string) ledger.Event {
		e := ledger.Event{
			AccountID: "acc", Date: time.Date(first.Year(), first.Month(), first.Day(), 12, 0, 0, 0, msk), OperationKind: kind,
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentShare
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	pt := func(days int, v string) series.Point {
		return series.Point{Date: first.AddDate(0, 0, days), Value: decimal.RequireFromString(v)}
	}
	p := &load.Portfolio{Events: []ledger.Event{at(ledger.KindDeposit, "", "1000", ""), at(ledger.KindBuy, "a", "-1000", "10")}}
	m := &load.Market{Prices: map[string]series.Series{"a": {pt(0, "100"), pt(243, "125"), pt(486, "100"), pt(730, "121")}}}
	d := data(p, m, nil, today)

	got, err := indicators(d, "RUB", []string{"acc"}, "5y")
	if err != nil {
		t.Fatal(err)
	}
	if got.Calmar != "0.50" || got.TWRAnnual != "10.00" {
		t.Errorf("5 лет при счёте на 2 года: Калмар %s (%s %% в год), want 0.50 (10.00)", got.Calmar, got.TWRAnnual)
	}
	// у того же счёта «12М» — год есть: годовые по последнему году.
	if got, err := indicators(d, "RUB", []string{"acc"}, "12m"); err != nil || got.TWRAnnual == "" {
		t.Errorf("12М: %q, %v", got.TWRAnnual, err)
	}

	// счёт моложе года — «—» даже за «5 лет».
	young := data(p, m, nil, first.AddDate(0, 0, 300))
	if got, err := indicators(young, "RUB", []string{"acc"}, "5y"); err != nil || got.Calmar != "" {
		t.Errorf("счёт на 300 дней: Калмар %q, %v; want пусто", got.Calmar, err)
	}
}

// Годовые только на отрезке от года (GIPS). Те же 2 года, что в TestMetricsCalmar: цена 100 → 125 → 100 → 121.
// «6М» — меньше года: MWR годовых и Калмар пустые, хотя деньги и рост есть. «12М» — год: оба есть
// (в последнем году цена 125 → 100 → 121, просадка 20 %).
func TestMetricsAnnualOnlyFromYear(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	start := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	at := func(kind ledger.OperationKind, asset, amount, qty string) ledger.Event {
		e := ledger.Event{
			AccountID: "acc", Date: time.Date(2024, time.January, 1, 12, 0, 0, 0, msk), OperationKind: kind,
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", ledger.InstrumentShare
			e.Quantity = decimal.RequireFromString(qty)
		}
		return e
	}
	pt := func(days int, v string) series.Point {
		return series.Point{Date: start.AddDate(0, 0, days), Value: decimal.RequireFromString(v)}
	}
	p := &load.Portfolio{Events: []ledger.Event{at(ledger.KindDeposit, "", "1000", ""), at(ledger.KindBuy, "a", "-1000", "10")}}
	m := &load.Market{Prices: map[string]series.Series{"a": {pt(0, "100"), pt(243, "125"), pt(486, "100"), pt(730, "121")}}}
	d := data(p, m, nil, start.AddDate(0, 0, 730))

	half, err := indicators(d, "RUB", []string{"acc"}, "6m")
	if err != nil {
		t.Fatal(err)
	}
	if half.MWR != "" || half.Calmar != "" || half.TWRAnnual != "" {
		t.Errorf("6М: MWR %q, Калмар %q (%q %% в год); want пусто", half.MWR, half.Calmar, half.TWRAnnual)
	}
	year, err := indicators(d, "RUB", []string{"acc"}, "12m")
	if err != nil {
		t.Fatal(err)
	}
	if year.MWR == "" || year.Calmar == "" || year.TWRAnnual == "" {
		t.Errorf("12М: MWR %q, Калмар %q (%q %% в год); want оба есть", year.MWR, year.Calmar, year.TWRAnnual)
	}
}
