package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Карточка бумаги: ряды с накануне периода, операции только этой бумаги и выбранных счетов
// от новых к старым, НКД у облигации отдельно, последняя стоимость — как в таблице бумаг.
// Цифры придуманы, чтобы считались в уме; разбор сделок с НКД тот же, что в ledger.ByInstrument.
func TestAsset(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	date := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	dec := decimal.RequireFromString
	at := func(account string, kind ledger.OperationKind, asset string, instrument ledger.InstrumentKind, amount, qty, nkd string, day time.Time) ledger.Event {
		e := ledger.Event{
			AccountID:     account,
			Date:          time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, msk),
			OperationKind: kind,
			Amount:        money.Money{Amount: dec(amount), Currency: "RUB"},
			BaseAmount:    money.Money{Amount: dec(amount), Currency: "RUB"},
		}
		if asset != "" {
			e.AssetUID, e.InstrumentUID, e.InstrumentKind = asset, asset+"-uid", instrument
		}
		if qty != "" {
			e.Quantity = dec(qty)
		}
		if nkd != "" {
			e.AccruedInterest = money.Money{Amount: dec(nkd), Currency: "RUB"}
			e.BaseAccruedInterest = e.AccruedInterest
		}
		return e
	}
	share, bond := ledger.InstrumentShare, ledger.InstrumentBond
	from, today := date(time.March, 1), date(time.March, 5)

	p := &load.Portfolio{
		Accounts: []load.Account{
			{Account: tinvest.Account{ID: "acc-1", Name: "Брокерский"}},
			{Account: tinvest.Account{ID: "acc-2", Name: "ИИС"}},
			{Account: tinvest.Account{ID: "acc-3", Name: "Другой"}},
		},
		Events: []ledger.Event{
			at("acc-1", ledger.KindDeposit, "", "", "100000", "", "", date(time.January, 10)),
			at("acc-2", ledger.KindDeposit, "", "", "100000", "", "", date(time.January, 10)),
			at("acc-3", ledger.KindDeposit, "", "", "100000", "", "", date(time.January, 10)),
			// до периода: в список операций не попадает.
			at("acc-1", ledger.KindBuy, "a", share, "-1000", "10", "", date(time.January, 10)),
			// в периоде: продажа, дивиденд с налогом, покупка на втором счёте.
			at("acc-1", ledger.KindSell, "a", share, "650", "5", "", date(time.March, 2)),
			at("acc-1", ledger.KindDividend, "a", share, "40", "", "", date(time.March, 3)),
			at("acc-1", ledger.KindTax, "a", share, "-5", "", "", date(time.March, 3)),
			at("acc-2", ledger.KindBuy, "a", share, "-1300", "10", "", date(time.March, 4)),
			// третий счёт не выбран; другая бумага — не в карточке «a».
			at("acc-3", ledger.KindBuy, "a", share, "-130", "1", "", date(time.March, 4)),
			// облигация: 2 шт. по 98% от 1000 = 1960 и НКД 20, заплачено 1980; купон 30.
			at("acc-1", ledger.KindBuy, "b", bond, "-1980", "2", "20", date(time.March, 2)),
			at("acc-1", ledger.KindCoupon, "b", bond, "30", "", "", date(time.March, 4)),
		},
	}
	m := &load.Market{
		Prices: map[string]series.Series{
			"a": {
				{Date: date(time.January, 10), Value: dec("100")},
				{Date: date(time.February, 28), Value: dec("120")},
				{Date: date(time.March, 4), Value: dec("130")},
				{Date: today, Value: dec("140")},
			},
			"b": {{Date: date(time.March, 2), Value: dec("98")}, {Date: today, Value: dec("99")}},
		},
		Bonds: map[string]snapshot.Bond{"b": {
			Nominal: series.Series{{Date: date(time.March, 1), Value: dec("1000")}},
			NKD:     series.Series{{Date: date(time.March, 1), Value: dec("10")}, {Date: today, Value: dec("12")}},
		}},
	}
	d := data(p, m, nil, today)
	accounts := []string{"acc-1", "acc-2"}

	got, err := asset(d, "RUB", from, accounts, "a")
	if err != nil {
		t.Fatal(err)
	}
	// цена «a» с 28 февраля (накануне периода) по 5 марта: 120 до 3 марта, 130, 140.
	wantPrices := []Point{
		{"2026-02-28", "120.00"}, {"2026-03-01", "120.00"}, {"2026-03-02", "120.00"},
		{"2026-03-03", "120.00"}, {"2026-03-04", "130.00"}, {"2026-03-05", "140.00"},
	}
	if !slices.Equal(got.Prices, wantPrices) {
		t.Errorf("prices:\n got  %v\n want %v", got.Prices, wantPrices)
	}
	// стоимость: 10 шт. до продажи 2 марта, потом 5, с 4 марта 15 (третий счёт не выбран).
	wantValues := []Point{
		{"2026-02-28", "1200.00"}, {"2026-03-01", "1200.00"}, {"2026-03-02", "600.00"},
		{"2026-03-03", "600.00"}, {"2026-03-04", "1950.00"}, {"2026-03-05", "2100.00"},
	}
	if !slices.Equal(got.Values, wantValues) {
		t.Errorf("values:\n got  %v\n want %v", got.Values, wantValues)
	}
	wantOps := []AssetOperation{
		{Date: "2026-03-04", Kind: "buy", Account: "ИИС", Quantity: "10", Price: "130.00", Amount: "-1300.00"},
		{Date: "2026-03-03", Kind: "dividend", Account: "Брокерский", Amount: "40.00"},
		{Date: "2026-03-03", Kind: "tax", Account: "Брокерский", Amount: "-5.00"},
		{Date: "2026-03-02", Kind: "sell", Account: "Брокерский", Quantity: "5", Price: "130.00", Amount: "650.00"},
	}
	if !slices.Equal(got.Operations, wantOps) {
		t.Errorf("operations:\n got  %+v\n want %+v", got.Operations, wantOps)
	}

	// последняя стоимость — та же, что в таблице бумаг.
	table, err := positionTable(d, "RUB", from, accounts, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range table.Positions {
		if row.Key == "a" && row.Value != got.Values[len(got.Values)-1].Value {
			t.Errorf("last value %s, table %s", got.Values[len(got.Values)-1].Value, row.Value)
		}
	}

	// облигация: цена в рублях без НКД (98% и 99% от 1000), с 2 марта: раньше цены нет;
	// у покупки цена 980 за штуку, НКД 20 отдельно, сумма с НКД.
	b, err := asset(d, "RUB", from, accounts, "b")
	if err != nil {
		t.Fatal(err)
	}
	wantBondPrices := []Point{{"2026-03-02", "980.00"}, {"2026-03-03", "980.00"}, {"2026-03-04", "980.00"}, {"2026-03-05", "990.00"}}
	if !slices.Equal(b.Prices, wantBondPrices) {
		t.Errorf("bond prices:\n got  %v\n want %v", b.Prices, wantBondPrices)
	}
	// стоимость на сегодня 2 × (990 + 12) = 2004.
	if last := b.Values[len(b.Values)-1]; last != (Point{"2026-03-05", "2004.00"}) {
		t.Errorf("bond last value %v, want 2004.00", last)
	}
	// цена в таблице бумаг — последняя точка графика цены, у облигации тоже без НКД; средняя цена 1960 / 2 = 980.
	for _, row := range table.Positions {
		if row.Key == "b" && (row.Price != b.Prices[len(b.Prices)-1].Value || row.Average != "980.00") {
			t.Errorf("bond row: price %s, average %s; want %s, 980.00", row.Price, row.Average, b.Prices[len(b.Prices)-1].Value)
		}
	}
	wantBondOps := []AssetOperation{
		{Date: "2026-03-04", Kind: "coupon", Account: "Брокерский", Amount: "30.00"},
		{Date: "2026-03-02", Kind: "buy", Account: "Брокерский", Quantity: "2", Price: "980.00", NKD: "20.00", Amount: "-1980.00"},
	}
	if !slices.Equal(b.Operations, wantBondOps) {
		t.Errorf("bond operations:\n got  %+v\n want %+v", b.Operations, wantBondOps)
	}

	if _, err := asset(d, "RUB", from, accounts, "unknown"); err == nil {
		t.Error("unknown key: want error")
	}
}

// Облигация за доллары в операциях карточки: цена и НКД в рублях по курсу дня сделки.
// Цифры те же, что в ledger.TestApplyBaseBondAccruedInterest: покупка 10 шт. за 1000 $ + НКД 10 $
// по 80 ₽, продажа 4 шт. за 400 $ + НКД 20 $ по 90 ₽.
func TestAssetOperationsForeignBond(t *testing.T) {
	buyDay := time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC)
	sellDay := time.Date(2026, time.April, 1, 12, 0, 0, 0, time.UTC)
	rates := map[time.Time]decimal.Decimal{buyDay: decimal.NewFromInt(80), sellDay: decimal.NewFromInt(90)}
	usd := func(s string) money.Money { return money.Money{Amount: decimal.RequireFromString(s), Currency: "USD"} }
	trade := func(kind ledger.OperationKind, day time.Time, amount, nkd, qty string) ledger.Event {
		return ledger.Event{
			AccountID: "acc", Date: day, OperationKind: kind, AssetUID: "ub", InstrumentUID: "ub-uid",
			InstrumentKind: ledger.InstrumentBond, Quantity: decimal.RequireFromString(qty),
			Amount: usd(amount), AccruedInterest: usd(nkd),
		}
	}
	events := []ledger.Event{
		trade(ledger.KindBuy, buyDay, "-1010", "10", "10"),
		trade(ledger.KindSell, sellDay, "420", "20", "4"),
	}
	if err := ledger.ApplyBase(events, convFunc(func(m money.Money, d time.Time) (money.Money, error) {
		return money.Money{Amount: m.Amount.Mul(rates[d]), Currency: "RUB"}, nil
	})); err != nil {
		t.Fatal(err)
	}
	p := &load.Portfolio{
		Accounts: []load.Account{{Account: tinvest.Account{ID: "acc", Name: "Брокерский"}}},
		Events:   events,
	}
	d := data(p, &load.Market{}, nil, time.Date(2026, time.April, 2, 0, 0, 0, 0, time.UTC))

	got := assetOperations(d, []string{"acc"}, "ub", time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC))
	// продажа: (37 800 − 1 800) / 4 = 9 000 за штуку; покупка: (80 800 − 800) / 10 = 8 000.
	want := []AssetOperation{
		{Date: "2026-04-01", Kind: "sell", Account: "Брокерский", Quantity: "4", Price: "9000.00", NKD: "1800.00", Amount: "37800.00"},
		{Date: "2026-03-02", Kind: "buy", Account: "Брокерский", Quantity: "10", Price: "8000.00", NKD: "800.00", Amount: "-80800.00"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations:\n got  %+v\n want %+v", got, want)
	}
}

type convFunc func(money.Money, time.Time) (money.Money, error)

func (f convFunc) ToBase(m money.Money, d time.Time) (money.Money, error) { return f(m, d) }
