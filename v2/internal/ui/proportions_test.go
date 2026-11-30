package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/fx"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// proportionsData — счёт «acc»: 10 SBER по 300 и фонд денежного рынка на 5000 вне целей.
// Цены — последние свечи инструментов целей; курс юаня 11.5. Цифры круглые, чтобы план считался в уме.
func proportionsData(targets ...load.Target) *load.Data {
	msk := time.FixedZone("MSK", 3*60*60)
	today := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	buy := func(asset, amount, qty string) ledger.Event {
		return ledger.Event{
			AccountID: "acc", Date: time.Date(2026, time.November, 2, 12, 0, 0, 0, msk), OperationKind: ledger.KindBuy,
			AssetUID: asset, InstrumentUID: asset + "-uid", InstrumentKind: ledger.InstrumentShare, Quantity: decimal.RequireFromString(qty),
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
	}
	point := func(v string) series.Point { return series.Point{Date: today, Value: decimal.RequireFromString(v)} }
	bought := func(v string) series.Point {
		return series.Point{Date: time.Date(2026, time.November, 2, 0, 0, 0, 0, time.UTC), Value: decimal.RequireFromString(v)}
	}
	d := data(&load.Portfolio{
		Accounts: []load.Account{{}},
		Events:   []ledger.Event{buy("sber", "-3000", "10"), buy("tmon", "-5000", "1")},
		Rates:    fx.New("RUB", map[string]series.Series{"CNY": {point("11.5")}}),
	}, &load.Market{
		Prices: map[string]series.Series{"sber": {bought("300"), point("300")}, "tmon": {bought("5000"), point("5000")}},
		Bonds: map[string]snapshot.Bond{
			"ofz-held": {Nominal: series.Series{point("1000")}, NKD: series.Series{point("7")}},
		},
	}, map[string]decimal.Decimal{"acc": decimal.NewFromInt(7000)}, today)
	d.Exchange = []load.ExchangeEntry{
		{UID: "sber-uid", Key: "sber", Ticker: "SBER", Name: "Сбербанк", Kind: "share", Lot: 1, Currency: "rub", Logo: "sber.png"},
		{UID: "lkoh-uid", Key: "lkoh", Ticker: "LKOH", Name: "ЛУКОЙЛ", Kind: "share", Lot: 1, Currency: "rub"},
		{UID: "cny-uid", Key: "cny", Ticker: "9988", Name: "Alibaba", Kind: "share", Lot: 10, Currency: "cny"},
		{UID: "ofz-new-uid", Key: "ofz-new", Ticker: "SU26238RMFS4", Kind: "bond", Lot: 1, Currency: "rub",
			Nominal: decimal.NewFromInt(1000), NominalCurrency: "rub", Aci: decimal.RequireFromString("12.34")},
		{UID: "ofz-cny-uid", Key: "ofz-cny", Ticker: "RU000A10DQA8", Kind: "bond", Lot: 1, Currency: "rub",
			Nominal: decimal.NewFromInt(100), NominalCurrency: "cny", Aci: decimal.NewFromInt(2)},
		{UID: "ofz-held-uid", Key: "ofz-held", Ticker: "SU26250RMFS9", Kind: "bond", Lot: 1, Currency: "rub",
			Nominal: decimal.NewFromInt(500), NominalCurrency: "rub", Aci: decimal.NewFromInt(99)},
	}
	d.TargetPrices = map[string]series.Point{
		"sber-uid": point("300"), "lkoh-uid": point("800"), "cny-uid": point("40"),
		"ofz-new-uid": point("95"), "ofz-cny-uid": point("90"), "ofz-held-uid": point("101"),
	}
	d.Portfolio.Accounts[0].Account.ID = "acc"
	d.Targets = map[string][]load.Target{"acc": targets}
	return d
}

func TestProportions(t *testing.T) {
	d := proportionsData(load.Target{Key: "sber", UID: "sber-uid", Weight: "60"}, load.Target{Key: "lkoh", UID: "lkoh-uid", Weight: "40"})
	got, err := proportions(d, "RUB", "acc", d.BrokerCash["acc"], decimal.Zero, false)
	if err != nil {
		t.Fatal(err)
	}
	// всего для плана = SBER 3000 + деньги 7000 = 10 000, фонд на 5000 вне целей не считается.
	// SBER: цель 6000, есть 3000 → 10 лотов по 300; LKOH: цель 4000 → 5 лотов по 800. Сдачи нет.
	// Доли — от всего счёта: 3000 + 5000 + 7000 = 15 000; свободные деньги уже в нём, счёт после тот же.
	if !got.Planned || got.Total != "100" || got.Cash != "7000.00" || got.Invested != "7000.00" || got.Leftover != "0.00" {
		t.Fatalf("итоги %+v", got)
	}
	want := []ProportionRow{
		{Key: "sber", UID: "sber-uid", Ticker: "SBER", Name: "Сбербанк", Logo: "/logos/sber.png", Currency: "RUB", Target: "60",
			Share: "20.00", Lots: 10, Amount: "3000.00", ShareAfter: "40.00", LotPrice: "300.00", PriceDate: "2026-11-27"},
		{Key: "lkoh", UID: "lkoh-uid", Ticker: "LKOH", Name: "ЛУКОЙЛ", Currency: "RUB", Target: "40",
			Share: "0.00", Lots: 5, Amount: "4000.00", ShareAfter: "26.67", LotPrice: "800.00", PriceDate: "2026-11-27"},
	}
	for i := range want {
		if got.Rows[i] != want[i] {
			t.Errorf("строка %d:\n got %+v\nwant %+v", i, got.Rows[i], want[i])
		}
	}
}

func TestLotPrices(t *testing.T) {
	d := proportionsData(
		load.Target{Key: "cny", UID: "cny-uid", Weight: "25"},
		load.Target{Key: "ofz-new", UID: "ofz-new-uid", Weight: "25"},
		load.Target{Key: "ofz-cny", UID: "ofz-cny-uid", Weight: "25"},
		load.Target{Key: "ofz-held", UID: "ofz-held-uid", Weight: "20"},
	)
	got, err := proportions(d, "RUB", "acc", decimal.NewFromInt(100000), decimal.Zero, false)
	if err != nil {
		t.Fatal(err)
	}
	// сумма целей 95 %: плана нет, цены и доли сейчас есть.
	if got.Planned || got.Total != "95" || got.Invested != "" || got.Rows[0].Amount != "" {
		t.Errorf("итоги %+v", got)
	}
	prices := []string{
		"4600.00", // акция в юанях: 40 × лот 10 × курс 11.5
		"962.34",  // новая облигация: 95 % × 1000 / 100 + НКД 12.34 из справочника
		"1058.00", // облигация за рубли с номиналом в юанях: (90 % × 100 / 100 + НКД 2) × 11.5
		"1017.00", // облигация из книги: как snapshot, номинал 1000 и НКД 7 по данным книги, не справочника
	}
	for i, want := range prices {
		if r := got.Rows[i]; r.LotPrice != want || r.NoPrice || r.PriceDate != "2026-11-27" {
			t.Errorf("%s: цена лота %q на %s, want %s", r.Ticker, r.LotPrice, r.PriceDate, want)
		}
	}
	if got.Rows[0].Currency != "CNY" {
		t.Errorf("валюта = %q, want CNY", got.Rows[0].Currency)
	}
}

func TestProportionsWithoutPrice(t *testing.T) {
	d := proportionsData(load.Target{Key: "sber", UID: "sber-uid", Weight: "50"}, load.Target{Key: "lkoh", UID: "lkoh-uid", Weight: "50"})
	delete(d.TargetPrices, "lkoh-uid")
	got, err := proportions(d, "RUB", "acc", decimal.NewFromInt(7000), decimal.Zero, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Planned || got.Total != "100" || got.Rows[0].NoPrice || !got.Rows[1].NoPrice || got.Rows[1].LotPrice != "" {
		t.Errorf("план без цены LKOH: %+v", got)
	}

	// курса валюты нет — тоже нет цены.
	d.Portfolio.Rates = fx.New("RUB", nil)
	d.TargetPrices["lkoh-uid"] = d.TargetPrices["sber-uid"]
	d.Targets["acc"][1] = load.Target{Key: "cny", UID: "cny-uid", Weight: "50"}
	if got, _ := proportions(d, "RUB", "acc", decimal.NewFromInt(7000), decimal.Zero, false); got.Planned || !got.Rows[1].NoPrice {
		t.Errorf("без курса юаня: %+v", got.Rows[1])
	}
}

func TestCheckTargets(t *testing.T) {
	got, err := checkTargets([]TargetInput{{Key: "a", UID: "a-rub", Weight: " 33,33 "}, {Key: "b", UID: "b-rub", Weight: ""}, {Key: "c", UID: "c-cny", Weight: "100"}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Weight != "33.33" || got[1].Weight != "" || got[2].Weight != "100" {
		t.Errorf("доли %+v", got)
	}
	for _, bad := range [][]TargetInput{
		{{Key: "a", UID: "a", Weight: "100.01"}},
		{{Key: "a", UID: "a", Weight: "-1"}},
		{{Key: "a", UID: "a", Weight: "десять"}},
		{{Key: "a", UID: "a-rub", Weight: "10"}, {Key: "a", UID: "a-cny", Weight: "10"}},
		{{Key: "", UID: "a", Weight: "10"}},
	} {
		if _, err := checkTargets(bad); err == nil {
			t.Errorf("%+v: нет ошибки", bad)
		}
	}
}

// holding — позиция счёта «acc» для тестов долей: ключ, вид, количество и цена в рублях за штуку.
type holding struct {
	key   string
	kind  ledger.InstrumentKind
	qty   string
	price string
}

// accountData — счёт «acc» с позициями holdings, купленными 2 ноября на внесённые деньги:
// рублей на счёте не остаётся, у брокера тоже 0 — расхождения нет, стоимость счёта = сумма позиций.
func accountData(holdings []holding, entries []load.ExchangeEntry, targets ...load.Target) *load.Data {
	msk := time.FixedZone("MSK", 3*60*60)
	bought := time.Date(2026, time.November, 2, 12, 0, 0, 0, msk)
	today := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	rub := func(v decimal.Decimal) money.Money { return money.Money{Amount: v, Currency: "RUB"} }

	var events []ledger.Event
	prices := make(map[string]series.Series)
	total := decimal.Zero
	byAsset := map[string]string{}
	for _, h := range holdings {
		qty, price := decimal.RequireFromString(h.qty), decimal.RequireFromString(h.price)
		cost := qty.Mul(price)
		total = total.Add(cost)
		e := ledger.Event{AccountID: "acc", Date: bought, OperationKind: ledger.KindBuy, InstrumentKind: h.kind,
			Quantity: qty, Amount: rub(cost.Neg()), BaseAmount: rub(cost.Neg())}
		switch h.kind {
		case ledger.InstrumentCurrency:
			e.AssetUID = h.key + "-asset"
			byAsset[e.AssetUID] = h.key
		case ledger.InstrumentFutures:
			e.InstrumentUID = h.key
		default:
			e.AssetUID, e.InstrumentUID = h.key, h.key+"-uid"
		}
		events = append(events, e)
		if h.kind != ledger.InstrumentFutures {
			prices[h.key] = series.Series{{Date: series.Day(bought), Value: price}, {Date: today, Value: price}}
		}
	}
	deposit := ledger.Event{AccountID: "acc", Date: bought.Add(-time.Hour), OperationKind: ledger.KindDeposit, Amount: rub(total), BaseAmount: rub(total)}

	d := data(&load.Portfolio{
		Accounts:   []load.Account{{Account: tinvest.Account{ID: "acc"}}},
		Events:     append([]ledger.Event{deposit}, events...),
		Currencies: convert.Currencies{ByAsset: byAsset},
		Rates:      fx.New("RUB", nil),
	}, &load.Market{Prices: prices}, map[string]decimal.Decimal{"acc": decimal.Zero}, today)
	d.Exchange = entries
	d.Targets = map[string][]load.Target{"acc": targets}
	d.TargetPrices = map[string]series.Point{}
	for _, t := range targets {
		for _, h := range holdings {
			if h.key == t.Key {
				d.TargetPrices[t.UID] = series.Point{Date: today, Value: decimal.RequireFromString(h.price)}
			}
		}
	}
	return d
}

func TestProportionsAccountShares(t *testing.T) {
	// На счёте SBER 30 000, LKOH 70 000 и денежный рынок 700 000 — его нет в целях. Счёт 800 000.
	// Лоты по одной бумаге: SBER 3 000, LKOH 5 000, фонд 1 000 — чтобы лоты делились без остатка.
	d := accountData([]holding{
		{"sber", ledger.InstrumentShare, "10", "3000"},
		{"lkoh", ledger.InstrumentShare, "14", "5000"},
		{"tmon", ledger.InstrumentETF, "700", "1000"},
	}, []load.ExchangeEntry{
		{UID: "sber-uid", Key: "sber", Ticker: "SBER", Kind: "share", Lot: 1, Currency: "rub", SellAvailable: true},
		{UID: "lkoh-uid", Key: "lkoh", Ticker: "LKOH", Kind: "share", Lot: 1, Currency: "rub", SellAvailable: true},
		{UID: "tmon-uid", Key: "tmon", Ticker: "TMON@", Kind: "etf", Lot: 1, Currency: "rub", SellAvailable: true},
	}, load.Target{Key: "sber", UID: "sber-uid", Weight: "60"}, load.Target{Key: "lkoh", UID: "lkoh-uid", Weight: "40"})
	amount := decimal.NewFromInt(300000)

	// Без продаж: всего для плана 100 000 + 300 000; SBER +210 000 (70 лотов), LKOH +90 000 (18 лотов).
	// Доли от всего счёта: до — 30 000 / 800 000 = 3,75 %, 70 000 / 800 000 = 8,75 %;
	// после — 240 000 / 1 100 000 = 21,82 %, 160 000 / 1 100 000 = 14,55 %. Фонда в плане нет.
	got, err := proportions(d, "RUB", "acc", amount, amount, false)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Planned || len(got.Rows) != 2 || len(got.Excluded) != 0 || got.Leftover != "0.00" {
		t.Fatalf("без продаж: %+v", got)
	}
	checkRow := func(name string, r ProportionRow, ticker, target, share, after string, lots int64) {
		t.Helper()
		if r.Ticker != ticker || r.Target != target || r.Share != share || r.ShareAfter != after || r.Lots != lots {
			t.Errorf("%s: %s цель %s, сейчас %s, после %s, %+d лотов; want %s %s %s %s %+d",
				name, r.Ticker, r.Target, r.Share, r.ShareAfter, r.Lots, ticker, target, share, after, lots)
		}
	}
	checkRow("без продаж", got.Rows[0], "SBER", "60", "3.75", "21.82", 70)
	checkRow("без продаж", got.Rows[1], "LKOH", "40", "8.75", "14.55", 18)

	// С продажами — весь счёт к целям: фонд с долей 0 продаётся целиком, 700 лотов на 700 000.
	// Всего 1 100 000: SBER до 660 000 (+210 лотов), LKOH до 440 000 (+74 лота), ровно 60 % и 40 %.
	got, err = proportions(d, "RUB", "acc", amount, amount, true)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Planned || len(got.Rows) != 3 || len(got.Excluded) != 0 || got.Leftover != "0.00" || got.Invested != "300000.00" {
		t.Fatalf("с продажами: %+v", got)
	}
	checkRow("с продажами", got.Rows[0], "SBER", "60", "3.75", "60.00", 210)
	checkRow("с продажами", got.Rows[1], "LKOH", "40", "8.75", "40.00", 74)
	checkRow("с продажами", got.Rows[2], "TMON@", "0", "87.50", "0.00", -700)
	if r := got.Rows[2]; r.Amount != "-700000.00" || r.LotPrice != "1000.00" || r.UID != "tmon-uid" || r.PriceDate != "2026-11-27" {
		t.Errorf("фонд: %+v", r)
	}

	// Свободные деньги (0 ₽): счёт после плана тот же 800 000; продажа фонда идёт в цели, доли от 800 000.
	got, err = proportions(d, "RUB", "acc", decimal.Zero, decimal.Zero, true)
	if err != nil {
		t.Fatal(err)
	}
	// SBER до 480 000: +150 лотов; LKOH до 320 000: +50 лотов.
	checkRow("свободные", got.Rows[0], "SBER", "60", "3.75", "60.00", 150)
	checkRow("свободные", got.Rows[1], "LKOH", "40", "8.75", "40.00", 50)
}

func TestProportionsExcluded(t *testing.T) {
	// Вне целей: доллары, фьючерс, акция, которую брокер не даёт продать, и бумага, которой нет в справочнике.
	d := accountData([]holding{
		{"sber", ledger.InstrumentShare, "10", "3000"},
		{"USD", ledger.InstrumentCurrency, "100", "90"},
		{"si-uid", ledger.InstrumentFutures, "1", "0"},
		{"frozen", ledger.InstrumentShare, "5", "100"},
		{"gone", ledger.InstrumentShare, "1", "1000"},
	}, []load.ExchangeEntry{
		{UID: "sber-uid", Key: "sber", Ticker: "SBER", Kind: "share", Lot: 1, Currency: "rub", SellAvailable: true},
		{UID: "frozen-uid", Key: "frozen", Ticker: "FRZN", Kind: "share", Lot: 1, Currency: "rub"},
	}, load.Target{Key: "sber", UID: "sber-uid", Weight: "100"})
	d.Catalog = map[string]load.CatalogEntry{
		"USD": {Ticker: "USD"}, "si-uid": {Ticker: "SiZ6"}, "frozen": {Ticker: "FRZN"}, "gone": {Ticker: "RU000GONE"},
	}

	got, err := proportions(d, "RUB", "acc", decimal.NewFromInt(3000), decimal.NewFromInt(3000), true)
	if err != nil {
		t.Fatal(err)
	}
	// ничего не продаётся: в плане только цель; все четыре — в «Не участвуют».
	if len(got.Rows) != 1 || got.Rows[0].Ticker != "SBER" || got.Rows[0].Lots != 1 {
		t.Errorf("строки %+v", got.Rows)
	}
	if want := "FRZN RU000GONE SiZ6 USD"; strings.Join(got.Excluded, " ") != want {
		t.Errorf("не участвуют %v, want %s", got.Excluded, want)
	}
	// без продаж список пуст: позиции вне целей и так не участвуют.
	got, _ = proportions(d, "RUB", "acc", decimal.NewFromInt(3000), decimal.NewFromInt(3000), false)
	if len(got.Excluded) != 0 {
		t.Errorf("без продаж: не участвуют %v", got.Excluded)
	}
}

// Облигация с номиналом в юанях (ОФЗ 33 CNY): цена лота из портфеля — по номиналу и НКД книги,
// которые load уже перевёл в рубли, — совпадает с ценой той же бумаги вне портфеля
// (номинал и НКД из справочника в юанях × курс). 96,87 %, номинал 10 000, НКД 333,70, курс 12,3135.
func TestLotPriceForeignNominalBond(t *testing.T) {
	d := proportionsData(load.Target{Key: "ofz-cny", UID: "ofz-cny-uid", Weight: "100"})
	today := d.Today
	rate := decimal.RequireFromString("12.3135")
	d.Portfolio.Rates = fx.New("RUB", map[string]series.Series{"CNY": {{Date: today, Value: rate}}})
	for i, e := range d.Exchange {
		if e.UID == "ofz-cny-uid" {
			d.Exchange[i].Nominal, d.Exchange[i].Aci = decimal.NewFromInt(10000), decimal.RequireFromString("333.70")
		}
	}
	d.TargetPrices["ofz-cny-uid"] = series.Point{Date: today, Value: decimal.RequireFromString("96.87")}

	price := func() string {
		t.Helper()
		e := describe(d, d.Targets["acc"][0])
		p, _, ok := lotPrice(d, d.Targets["acc"][0], e)
		if !ok {
			t.Fatal("нет цены")
		}
		return p.StringFixed(2)
	}
	outside := price()
	// та же бумага в портфеле: номинал и НКД по дням в рублях, как их отдаёт load.assemble.
	d.Market.Bonds["ofz-cny"] = snapshot.Bond{
		Nominal: series.Series{{Date: today, Value: decimal.NewFromInt(10000).Mul(rate)}},
		NKD:     series.Series{{Date: today, Value: decimal.RequireFromString("333.70").Mul(rate)}},
	}
	inside := price()
	if outside != "123389.89" || inside != outside {
		t.Errorf("вне портфеля %s, в портфеле %s; want обе 123389.89", outside, inside)
	}
}
