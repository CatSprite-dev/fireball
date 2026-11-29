package rebalance

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// sberLkoh — SBER 60 %, сейчас 30 000, лот 3 000; LKOH 40 %, сейчас 70 000, лот 5 900.
func sberLkoh(cash string, sells bool) Input {
	return Input{
		Targets: []Target{
			{Key: "SBER", Weight: d("0.6"), Value: d("30000"), LotPrice: d("3000")},
			{Key: "LKOH", Weight: d("0.4"), Value: d("70000"), LotPrice: d("5900")},
		},
		Cash:       d(cash),
		AllowSells: sells,
	}
}

type want struct {
	key    string
	lots   int64
	amount string
}

func check(t *testing.T, name string, got Plan, trades []want, leftover string) {
	t.Helper()
	if len(got.Trades) != len(trades) {
		t.Fatalf("%s: %d сделок, want %d: %+v", name, len(got.Trades), len(trades), got.Trades)
	}
	for i, w := range trades {
		g := got.Trades[i]
		if g.Key != w.key || g.Lots != w.lots || !g.Amount.Equal(d(w.amount)) {
			t.Errorf("%s: %s %+d лотов на %s, want %s %+d на %s", name, g.Key, g.Lots, g.Amount, w.key, w.lots, w.amount)
		}
	}
	if !got.Leftover.Equal(d(leftover)) {
		t.Errorf("%s: сдача %s, want %s", name, got.Leftover, leftover)
	}
}

func TestBuild(t *testing.T) {
	// a) всего 400 000: цели 240 000 и 160 000, разницы 210 000 и 90 000 = деньгам.
	// SBER 70 лотов, LKOH 90 000 / 5 900 = 15,25 → 15 лотов; сдача 300 000 − 210 000 − 88 500.
	plan, err := Build(sberLkoh("300000", false))
	if err != nil {
		t.Fatal(err)
	}
	check(t, "a", plan, []want{{"SBER", 70, "210000"}, {"LKOH", 15, "88500"}}, "1500")
	// доли после: 240 000 / 400 000 = 60 %, 158 500 / 400 000 = 39,625 %.
	if !plan.Trades[0].ShareBefore.Equal(d("0.075")) || !plan.Trades[0].ShareAfter.Equal(d("0.6")) || !plan.Trades[1].ShareAfter.Equal(d("0.39625")) {
		t.Errorf("a: доли %+v", plan.Trades)
	}

	// b) всего 110 000: SBER недобирает 36 000, LKOH перевешивает на 26 000 — без продаж отброшен.
	// Все 10 000 — в SBER: 3 лота.
	plan, err = Build(sberLkoh("10000", false))
	if err != nil {
		t.Fatal(err)
	}
	check(t, "b", plan, []want{{"SBER", 3, "9000"}, {"LKOH", 0, "0"}}, "1000")

	// c) с продажами: LKOH 26 000 / 5 900 = 4,4 → продать 4 лота (23 600); на SBER 10 000 + 23 600 = 33 600 → 11 лотов.
	plan, err = Build(sberLkoh("10000", true))
	if err != nil {
		t.Fatal(err)
	}
	check(t, "c", plan, []want{{"SBER", 11, "33000"}, {"LKOH", -4, "-23600"}}, "600")

	// d) денег нет, продавать нельзя — сделок нет.
	plan, err = Build(sberLkoh("0", false))
	if err != nil {
		t.Fatal(err)
	}
	check(t, "d", plan, []want{{"SBER", 0, "0"}, {"LKOH", 0, "0"}}, "0")

	// e) доли не дают 100 %.
	in := sberLkoh("10000", false)
	in.Targets[1].Weight = d("0.35")
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "0.95") {
		t.Errorf("e: err = %v, want про сумму долей 0.95", err)
	}

	// цена лота не положительная — ошибка с ключом бумаги (у бота такая бумага просто пропускалась).
	in = sberLkoh("10000", false)
	in.Targets[1].LotPrice = decimal.Zero
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "LKOH") {
		t.Errorf("цена лота 0: err = %v, want с ключом LKOH", err)
	}
}

// Если перевесов нет, сумма разниц равна деньгам и каждая бумага получает ровно свою разницу:
// после покупки (до округления лотов) все доли ровно целевые.
func TestBuildNoOvershoot(t *testing.T) {
	in := Input{
		Targets: []Target{
			{Key: "A", Weight: d("0.5"), Value: d("1000"), LotPrice: d("1")},
			{Key: "B", Weight: d("0.3"), Value: d("2000"), LotPrice: d("1")},
			{Key: "C", Weight: d("0.2"), Value: d("0"), LotPrice: d("1")},
		},
		Cash: d("7000"),
	}
	// всего 10 000: разницы 4 000 + 1 000 + 2 000 = 7 000 = деньгам.
	plan, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "без перелёта", plan, []want{{"A", 4000, "4000"}, {"B", 1000, "1000"}, {"C", 2000, "2000"}}, "0")
	for i, tr := range plan.Trades {
		if !tr.ShareAfter.Equal(in.Targets[i].Weight) {
			t.Errorf("%s: доля после %s, want %s", tr.Key, tr.ShareAfter, in.Targets[i].Weight)
		}
	}
}

// Второй проход по сдаче: дорогой лот не влезает в свою долю, но влезает в сдачу — как ОФЗ 33 CNY
// на живом счёте (лот 123 390). ОФЗ 50 %: доля 122 000 < лота, на первом проходе 0 лотов.
// B 50 %: 122 000 / 11 939 → 10 лотов, остаток 2 610. Сдача 122 000 + 2 610 = 124 610 ≥ лота ОФЗ → +1 лот.
func TestBuildLeftoverExpensiveLot(t *testing.T) {
	plan, err := Build(Input{
		Targets: []Target{
			{Key: "OFZ", Weight: d("0.5"), Value: d("0"), LotPrice: d("123390")},
			{Key: "B", Weight: d("0.5"), Value: d("0"), LotPrice: d("11939")},
		},
		Cash: d("244000"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// ОФЗ перелетела цель на 1 390, меньше чем на лот; лот B (11 939) в сдачу 1 220 уже не влезает.
	check(t, "дорогой лот", plan, []want{{"OFZ", 1, "123390"}, {"B", 10, "119390"}}, "1220")
}

// Сдачи хватает на лоты нескольких бумаг: каждый следующий лот — той, кому больше не хватает,
// среди тех, чей лот влезает. Всего 1 000, цели 500 / 300 / 200, никто ничего не держит.
func TestBuildLeftoverBiggestShortfall(t *testing.T) {
	targets := func(cPrice string) []Target {
		return []Target{
			{Key: "A", Weight: d("0.5"), Value: d("0"), LotPrice: d("300")},
			{Key: "B", Weight: d("0.3"), Value: d("0"), LotPrice: d("120")},
			{Key: "C", Weight: d("0.2"), Value: d("0"), LotPrice: d(cPrice)},
		}
	}

	// Первый проход: A 1 лот (не хватает 200), B 2 (60), C 2 по 90 (20); сдача 1 000 − 720 = 280.
	// Лот A (300) в 280 не влезает; B не хватает больше, чем C: +1 B (сдача 160), потом +1 C (сдача 70).
	plan, err := Build(Input{Targets: targets("90"), Cash: d("1000")})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "несколько лотов", plan, []want{{"A", 1, "300"}, {"B", 3, "360"}, {"C", 3, "270"}}, "70")

	// C по 150: первый проход — A 1 (не хватает 200), B 2 (60), C 1 (50); сдача 310.
	// Влезают лоты всех трёх, лот уходит A — ей не хватает больше всех; в сдачу 10 больше ничего.
	plan, err = Build(Input{Targets: targets("150"), Cash: d("1000")})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "больше не хватает", plan, []want{{"A", 2, "600"}, {"B", 2, "240"}, {"C", 1, "150"}}, "10")
}

// Тесты бота proporcia (internal/balancer) — те же данные и числа.

// TestDeficits бота: в портфеле 35 000 — GAZP 10 000, LKOH 5 000 и 20 000 деньгами.
// Цели 40/40/20: недобор SBER 14 000, GAZP 4 000, LKOH 2 000 — ровно 20 000 денег.
func TestBotDeficits(t *testing.T) {
	plan, err := Build(Input{
		Targets: []Target{
			{Key: "SBER", Weight: d("0.4"), Value: d("0"), LotPrice: d("2800")},
			{Key: "GAZP", Weight: d("0.4"), Value: d("10000"), LotPrice: d("1000")},
			{Key: "LKOH", Weight: d("0.2"), Value: d("5000"), LotPrice: d("500")},
		},
		Cash: d("20000"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// 14 000 / 2 800 = 5, 4 000 / 1 000 = 4, 2 000 / 500 = 4.
	check(t, "deficits", plan, []want{{"SBER", 5, "14000"}, {"GAZP", 4, "4000"}, {"LKOH", 4, "2000"}}, "0")
}

// TestDeficits_EmptyPortfolio бота: пустой портфель и нет денег — покупать нечего.
func TestBotEmptyPortfolio(t *testing.T) {
	plan, err := Build(Input{Targets: []Target{{Key: "SBER", Weight: d("1"), Value: d("0"), LotPrice: d("2800")}}})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "empty", plan, []want{{"SBER", 0, "0"}}, "0")
}

// TestLotsToBuy и TestLotsToBuy_RoundsDown, TestLotsToBuy_ZeroDeficit бота.
func TestBotLots(t *testing.T) {
	checks := []struct {
		amount, lotPrice string
		want             int64
	}{
		{"14000", "2800", 5}, // SBER: 280 × 10
		{"2000", "500", 4},   // LKOH: 500 × 1
		{"15000", "2800", 5}, // 5,35 → 5
		{"0", "2800", 0},
	}
	for _, c := range checks {
		if got := floorLots(d(c.amount), d(c.lotPrice)); got != c.want {
			t.Errorf("%s / %s: %d лотов, want %d", c.amount, c.lotPrice, got, c.want)
		}
	}
}

// TestAllocateCash* бота: деньги делятся пропорционально недобору.
func TestBotAllocate(t *testing.T) {
	checks := []struct {
		name              string
		gap, total, money string
		want              string
	}{
		{"LKOH 4000 из 5000, деньги 1000", "4000", "5000", "1000", "800"},
		{"PLZL 1000 из 5000, деньги 1000", "1000", "5000", "1000", "200"},
		{"поровну, деньги больше недобора", "4000", "8000", "20000", "10000"},
		{"единственный недобор больше денег", "100000", "100000", "500", "500"},
		{"LKOH 80000 из 100000, деньги 500", "80000", "100000", "500", "400"},
		{"PLZL 20000 из 100000, деньги 500", "20000", "100000", "500", "100"},
		{"денег нет", "4000", "4000", "0", "0"},
		{"недобора нет", "0", "0", "5000", "0"},
	}
	for _, c := range checks {
		if got := allocate(d(c.gap), d(c.total), d(c.money)); !got.Equal(d(c.want)) {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// TestCurrentWeights бота: SBER 10 000, LKOH 3 000 и 27 000 деньгами — всего 40 000.
// Доли до: 0,25 и 0,075; деньги в долю бумаг не входят.
func TestBotShares(t *testing.T) {
	plan, err := Build(Input{
		Targets: []Target{
			{Key: "SBER", Weight: d("0.5"), Value: d("10000"), LotPrice: d("1000")},
			{Key: "LKOH", Weight: d("0.5"), Value: d("3000"), LotPrice: d("3000")},
		},
		Cash: d("27000"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Trades[0].ShareBefore.Equal(d("0.25")) || !plan.Trades[1].ShareBefore.Equal(d("0.075")) {
		t.Errorf("доли до: %s, %s; want 0.25, 0.075", plan.Trades[0].ShareBefore, plan.Trades[1].ShareBefore)
	}

	// TestCurrentWeights_ZeroTotal бота: всего 0 — доли нулевые, без деления на ноль.
	plan, err = Build(Input{Targets: []Target{{Key: "SBER", Weight: d("1"), Value: d("0"), LotPrice: d("1")}}})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Trades[0].ShareBefore.IsZero() || !plan.Trades[0].ShareAfter.IsZero() {
		t.Errorf("всего 0: доли %+v", plan.Trades[0])
	}
}
