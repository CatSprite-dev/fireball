package load

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

func TestAssemble(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	at := func(d int) time.Time { return time.Date(2026, time.March, d, 12, 0, 0, 0, msk) }
	buy := func(asset string, kind ledger.InstrumentKind, amount, currency string) ledger.Event {
		return ledger.Event{
			AccountID: "acc", OperationID: asset, Date: at(3), OperationKind: ledger.KindBuy,
			AssetUID: asset, InstrumentUID: asset + "-uid", InstrumentKind: kind, Quantity: decimal.NewFromInt(1),
			Amount: money.Money{Amount: decimal.RequireFromString(amount), Currency: currency},
		}
	}
	deposit := ledger.Event{
		AccountID: "acc", OperationID: "dep", Date: at(2), OperationKind: ledger.KindDeposit,
		Amount: money.Money{Amount: decimal.NewFromInt(20000), Currency: "RUB"},
	}
	quote := func(units string) tinvest.Quotation { return tinvest.Quotation{Units: units} }
	candle := func(d int, close string) tinvest.Candle { return tinvest.Candle{Time: at(d), Close: quote(close)} }

	b := &book{
		// акция «a» куплена за 100 долларов, облигация «b» — за 1000 рублей.
		events: []ledger.Event{deposit, buy("a", ledger.InstrumentShare, "-100", "USD"), buy("b", ledger.InstrumentBond, "-1000", "RUB")},
		cur: convert.Currencies{Exchange: map[string]convert.CurrencyInstrument{
			"USD": {UID: "usd-tom", Nominal: decimal.NewFromInt(1)},
			"CNY": {UID: "cny-tom", Nominal: decimal.NewFromInt(1)},
			"HKD": {UID: "hkd-tom", Nominal: decimal.NewFromInt(1)},
		}},
		instruments: map[string]tinvest.Instrument{"a-uid": {UID: "a-uid", Currency: "usd"}},
		indexUIDs:   map[string]string{"MCFTR": "index-uid", "RUSFARIND": "rusfar-uid"},
		// в целях бумага в юанях, которой нет в книге, и бумага в валюте без биржевого инструмента.
		targets: map[string][]Target{"acc": {{Key: "c", UID: "c-uid", Weight: "50"}, {Key: "z", UID: "z-uid", Weight: "50"}}},
		targetEntries: map[string]ExchangeEntry{
			"c-uid": {UID: "c-uid", Key: "c", Kind: ExchangeShare, Currency: "cny"},
			"z-uid": {UID: "z-uid", Key: "z", Kind: ExchangeShare, Currency: "xau"},
		},
	}
	candles := map[string][]tinvest.Candle{
		// доллар: 90 до покупки, 100 через два дня.
		"usd-tom": {candle(2, "90"), candle(5, "100")},
		// акция в долларах: 11.
		"a-uid": {candle(5, "11")},
		// облигация в процентах от номинала: 101%.
		"b-uid":      {candle(5, "101")},
		"index-uid":  {candle(5, "3000")},
		"rusfar-uid": {candle(2, "2500"), candle(5, "2501.5")},
		"cny-tom":    {candle(4, "11.5")},
		"c-uid":      {candle(4, "40"), candle(3, "39")},
	}
	accrued := map[string][]tinvest.AccruedInterest{
		"b-uid": {
			{Date: at(3), Nominal: quote("1000"), Value: quote("5")},
			{Date: at(5), Nominal: quote("1000"), Value: quote("7")},
		},
	}
	events := len(b.events)

	d, err := assemble(b, candles, accrued, "RUB", day(5))
	if err != nil {
		t.Fatal(err)
	}

	check := func(name string, got, want decimal.Decimal) {
		t.Helper()
		if !got.Equal(want) {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	// покупка за 100 долларов по курсу дня покупки (90) — 9000 рублей.
	for _, e := range d.Portfolio.Events {
		if e.AssetUID == "a" {
			check("покупка a в рублях", e.BaseAmount.Amount, decimal.NewFromInt(-9000))
		}
	}
	// цена акции 5 марта: 11 долларов × 100 = 1100 рублей.
	price, ok := d.Market.Prices["a"].At(day(5))
	if !ok {
		t.Fatal("нет цены a на 5 марта")
	}
	check("цена a", price.Value, decimal.NewFromInt(1100))
	// облигация: цена в процентах без перевода, номинал 1000 и НКД 7 на 5 марта.
	bondPrice, _ := d.Market.Prices["b"].At(day(5))
	check("цена b, %", bondPrice.Value, decimal.NewFromInt(101))
	nominal, _ := d.Market.Bonds["b"].Nominal.At(day(5))
	nkd, _ := d.Market.Bonds["b"].NKD.At(day(5))
	check("номинал b", nominal.Value, decimal.NewFromInt(1000))
	check("НКД b", nkd.Value, decimal.NewFromInt(7))

	// оба индекса собраны, каждый по своим свечам.
	index := d.Indexes["MCFTR"]
	if len(index) != 1 || !index[0].Value.Equal(decimal.NewFromInt(3000)) {
		t.Errorf("MCFTR = %v, want одна точка 3000", index)
	}
	money := d.Indexes["RUSFARIND"]
	if len(money) != 2 || !money[1].Value.Equal(decimal.RequireFromString("2501.5")) {
		t.Errorf("RUSFARIND = %v, want две точки, последняя 2501.5", money)
	}
	// цель: последняя свеча в валюте торгов и курс её валюты; валюта без инструмента не ломает данные.
	if p := d.TargetPrices["c-uid"]; !p.Date.Equal(day(4)) || !p.Value.Equal(decimal.NewFromInt(40)) {
		t.Errorf("цена цели c = %+v, want 40 на 4 марта", p)
	}
	if _, ok := d.TargetPrices["z-uid"]; ok {
		t.Error("у цели z без свечей есть цена")
	}
	rate, err := d.Portfolio.Rates.Rate("CNY", day(5))
	if err != nil {
		t.Fatal(err)
	}
	check("курс CNY", rate, decimal.RequireFromString("11.5"))
	if len(d.Targets["acc"]) != 2 {
		t.Errorf("цели = %+v", d.Targets)
	}
	if !d.Today.Equal(day(5)) {
		t.Errorf("today = %s", d.Today)
	}
	// книга не меняется: курсы и ноги обмена — только в снимке.
	if len(b.events) != events || !b.events[1].BaseAmount.Amount.IsZero() {
		t.Errorf("assemble изменил книгу: %d событий, base %s", len(b.events), b.events[1].BaseAmount.Amount)
	}
}

func TestBrokerCash(t *testing.T) {
	rubles := func(units string, nano int32) tinvest.Position {
		return tinvest.Position{InstrumentUID: "rub-uid", Quantity: tinvest.Quotation{Units: units, Nano: nano}}
	}
	cur := convert.Currencies{ByUID: map[string]string{"rub-uid": "RUB", "usd-uid": "USD"}}
	accounts := []Account{
		// открытый счёт: у брокера 1000 рублей и доллары — доллары не считаются.
		{Account: tinvest.Account{ID: "open"}, Portfolio: &tinvest.Portfolio{Positions: []tinvest.Position{
			rubles("1000", 0),
			{InstrumentUID: "usd-uid", Quantity: tinvest.Quotation{Units: "5"}},
		}}},
		// закрытый счёт: портфеля нет — у брокера 0.
		{Account: tinvest.Account{ID: "closed"}},
		// у брокера 499.50.
		{Account: tinvest.Account{ID: "piggy"}, Portfolio: &tinvest.Portfolio{Positions: []tinvest.Position{
			rubles("499", 500_000_000),
		}}},
	}

	got, err := brokerCash(accounts, cur, "RUB")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"open": "1000", "closed": "0", "piggy": "499.5"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for id, w := range want {
		if !got[id].Equal(decimal.RequireFromString(w)) {
			t.Errorf("%s: got %s, want %s", id, got[id], w)
		}
	}
}
