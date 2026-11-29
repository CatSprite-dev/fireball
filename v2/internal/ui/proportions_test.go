package ui

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/fx"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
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
	got, err := proportions(d, "RUB", "acc", d.BrokerCash["acc"], false)
	if err != nil {
		t.Fatal(err)
	}
	// всего = SBER 3000 + деньги 7000 = 10 000, фонд на 5000 вне целей не считается.
	// SBER: цель 6000, есть 3000 → 10 лотов по 300; LKOH: цель 4000 → 5 лотов по 800. Сдачи нет.
	if !got.Planned || got.Total != "100" || got.Cash != "7000.00" || got.Invested != "7000.00" || got.Leftover != "0.00" {
		t.Fatalf("итоги %+v", got)
	}
	want := []ProportionRow{
		{Key: "sber", UID: "sber-uid", Ticker: "SBER", Name: "Сбербанк", Logo: "/logos/sber.png", Currency: "RUB", Target: "60",
			Share: "30.00", Lots: 10, Amount: "3000.00", ShareAfter: "60.00", LotPrice: "300.00", PriceDate: "2026-11-27"},
		{Key: "lkoh", UID: "lkoh-uid", Ticker: "LKOH", Name: "ЛУКОЙЛ", Currency: "RUB", Target: "40",
			Share: "0.00", Lots: 5, Amount: "4000.00", ShareAfter: "40.00", LotPrice: "800.00", PriceDate: "2026-11-27"},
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
	got, err := proportions(d, "RUB", "acc", decimal.NewFromInt(100000), false)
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
	got, err := proportions(d, "RUB", "acc", decimal.NewFromInt(7000), false)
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
	if got, _ := proportions(d, "RUB", "acc", decimal.NewFromInt(7000), false); got.Planned || !got.Rows[1].NoPrice {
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
