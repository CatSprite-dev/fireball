package load

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/fx"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// lotsData — счёт «acc»: в книге облигация ofz-held (номинал 1000, НКД 7 по данным книги) и акция sber.
// Последние свечи целей и справочник биржи — как перенесены из тестов Пропорций в ui; курс юаня 11.5.
func lotsData() *Data {
	msk := time.FixedZone("MSK", 3*60*60)
	today := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	point := func(v string) series.Point { return series.Point{Date: today, Value: decimal.RequireFromString(v)} }
	buy := func(asset string, kind ledger.InstrumentKind, amount string) ledger.Event {
		return ledger.Event{
			AccountID: "acc", Date: time.Date(2026, time.November, 2, 12, 0, 0, 0, msk), OperationKind: ledger.KindBuy,
			AssetUID: asset, InstrumentUID: asset + "-uid", InstrumentKind: kind, Quantity: decimal.NewFromInt(1),
			Amount:     money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
			BaseAmount: money.Money{Amount: decimal.RequireFromString(amount), Currency: "RUB"},
		}
	}
	return &Data{
		Portfolio: &Portfolio{
			Events: []ledger.Event{buy("ofz-held", ledger.InstrumentBond, "-1000"), buy("sber", ledger.InstrumentShare, "-300")},
			Rates:  fx.New("RUB", map[string]series.Series{"CNY": {point("11.5")}}),
		},
		Market: &Market{
			Prices: map[string]series.Series{"ofz-held": {point("101")}, "sber": {point("300")}},
			Bonds: map[string]snapshot.Bond{
				"ofz-held": {Nominal: series.Series{point("1000")}, NKD: series.Series{point("7")}},
			},
		},
		Exchange: []ExchangeEntry{
			{UID: "sber-uid", Key: "sber", Ticker: "SBER", Kind: "share", Lot: 1, Currency: "rub"},
			{UID: "lkoh-uid", Key: "lkoh", Ticker: "LKOH", Kind: "share", Lot: 1, Currency: "rub"},
			{UID: "cny-uid", Key: "cny", Ticker: "9988", Kind: "share", Lot: 10, Currency: "cny"},
			{UID: "ofz-new-uid", Key: "ofz-new", Ticker: "SU26238RMFS4", Kind: "bond", Lot: 1, Currency: "rub",
				Nominal: decimal.NewFromInt(1000), NominalCurrency: "rub", Aci: decimal.RequireFromString("12.34")},
			{UID: "ofz-cny-uid", Key: "ofz-cny", Ticker: "RU000A10DQA8", Kind: "bond", Lot: 1, Currency: "rub",
				Nominal: decimal.NewFromInt(100), NominalCurrency: "cny", Aci: decimal.NewFromInt(2)},
			{UID: "ofz-held-uid", Key: "ofz-held", Ticker: "SU26250RMFS9", Kind: "bond", Lot: 1, Currency: "rub",
				Nominal: decimal.NewFromInt(500), NominalCurrency: "rub", Aci: decimal.NewFromInt(99)},
		},
		TargetPrices: map[string]series.Point{
			"sber-uid": point("300"), "lkoh-uid": point("800"), "cny-uid": point("40"),
			"ofz-new-uid": point("95"), "ofz-cny-uid": point("90"), "ofz-held-uid": point("101"),
		},
		Today: today,
	}
}

func TestLotPrices(t *testing.T) {
	d := lotsData()
	prices := []struct {
		target Target
		want   string
	}{
		{Target{Key: "cny", UID: "cny-uid"}, "4600.00"},           // акция в юанях: 40 × лот 10 × курс 11.5
		{Target{Key: "ofz-new", UID: "ofz-new-uid"}, "962.34"},    // новая облигация: 95 % × 1000 / 100 + НКД 12.34 из справочника
		{Target{Key: "ofz-cny", UID: "ofz-cny-uid"}, "1058.00"},   // облигация за рубли с номиналом в юанях: (90 % × 100 / 100 + НКД 2) × 11.5
		{Target{Key: "ofz-held", UID: "ofz-held-uid"}, "1017.00"}, // облигация из книги: как snapshot, номинал 1000 и НКД 7 по данным книги, не справочника
	}
	for _, c := range prices {
		p, ok := d.TargetLotPrice(c.target)
		if !ok || p.Value.StringFixed(2) != c.want || !p.Date.Equal(d.Today) {
			t.Errorf("%s: цена лота %s на %s (%v), want %s", c.target.UID, p.Value.StringFixed(2), p.Date, ok, c.want)
		}
	}
}

func TestLotPricesWithoutPrice(t *testing.T) {
	d := lotsData()
	sber, lkoh := Target{Key: "sber", UID: "sber-uid"}, Target{Key: "lkoh", UID: "lkoh-uid"}
	cny, gone := Target{Key: "cny", UID: "cny-uid"}, Target{Key: "gone", UID: "gone-uid"}
	delete(d.TargetPrices, "lkoh-uid")
	d.TargetPrices["gone-uid"] = d.TargetPrices["sber-uid"]
	// нет свечи у LKOH, нет инструмента в справочнике у gone: цены нет.
	if _, ok := d.TargetLotPrice(lkoh); ok {
		t.Error("без свечи: есть цена")
	}
	if _, ok := d.TargetLotPrice(gone); ok {
		t.Error("без справочника: есть цена")
	}
	if _, ok := d.TargetLotPrice(sber); !ok {
		t.Error("SBER: нет цены")
	}

	// курса юаня нет — у бумаги в юанях тоже нет цены, у рублёвой есть.
	d.Portfolio.Rates = fx.New("RUB", nil)
	if _, ok := d.TargetLotPrice(cny); ok {
		t.Error("без курса юаня: есть цена")
	}
	if _, ok := d.TargetLotPrice(sber); !ok {
		t.Error("без курса юаня: у SBER нет цены")
	}
}

// Облигация с номиналом в юанях (ОФЗ 33 CNY): цена лота из портфеля — по номиналу и НКД книги,
// которые load уже перевёл в рубли, — совпадает с ценой той же бумаги вне портфеля
// (номинал и НКД из справочника в юанях × курс). 96,87 %, номинал 10 000, НКД 333,70, курс 12,3135.
func TestLotPriceForeignNominalBond(t *testing.T) {
	d := lotsData()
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
		p, ok := d.TargetLotPrice(Target{Key: "ofz-cny", UID: "ofz-cny-uid"})
		if !ok {
			t.Fatal("нет цены")
		}
		return p.Value.StringFixed(2)
	}
	outside := price()
	// та же бумага в портфеле: номинал и НКД по дням в рублях, как их отдаёт assemble.
	d.Market.Bonds["ofz-cny"] = snapshot.Bond{
		Nominal: series.Series{{Date: today, Value: decimal.NewFromInt(10000).Mul(rate)}},
		NKD:     series.Series{{Date: today, Value: decimal.RequireFromString("333.70").Mul(rate)}},
	}
	inside := price()
	if outside != "123389.89" || inside != outside {
		t.Errorf("вне портфеля %s, в портфеле %s; want обе 123389.89", outside, inside)
	}
}

func TestSellLot(t *testing.T) {
	d := lotsData()
	d.Exchange = []ExchangeEntry{
		// у SBER два инструмента для продажи: юаневый и рублёвый, берётся рублёвый; лот 10.
		{UID: "sber-cny", Key: "sber", Kind: "share", Lot: 10, Currency: "cny", SellAvailable: true},
		{UID: "sber-rub", Key: "sber", Kind: "share", Lot: 10, Currency: "rub", SellAvailable: true},
		{UID: "sber-off", Key: "sber", Kind: "share", Lot: 10, Currency: "rub"},
		{UID: "ofz-held-uid", Key: "ofz-held", Kind: "bond", Lot: 1, Currency: "rub", SellAvailable: true},
	}
	// SBER: 300 × 10; облигация из книги: 101 % × 1000 / 100 + НКД 7.
	for key, want := range map[string]struct{ uid, price string }{"sber": {"sber-rub", "3000.00"}, "ofz-held": {"ofz-held-uid", "1017.00"}} {
		s, ok := d.SellLot(key)
		if !ok || s.Entry.UID != want.uid || s.Price.Value.StringFixed(2) != want.price || !s.Price.Date.Equal(d.Today) {
			t.Errorf("%s: %+v (%v), want %s по %s", key, s, ok, want.uid, want.price)
		}
	}

	// продать нельзя — цены нет; нет цены в книге на сегодня — тоже нет.
	d.Exchange = d.Exchange[2:]
	delete(d.Market.Prices, "ofz-held")
	for _, key := range []string{"sber", "ofz-held"} {
		if s, ok := d.SellLot(key); ok {
			t.Errorf("%s: %+v, want нет записи", key, s)
		}
	}
}
