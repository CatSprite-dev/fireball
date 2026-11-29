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

func TestCatalog(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 12, 0, 0, 0, time.UTC) }
	buy := func(uid, asset string, kind ledger.InstrumentKind, d int) ledger.Event {
		return ledger.Event{
			AccountID: "acc", OperationID: uid, Date: day(d), OperationKind: ledger.KindBuy,
			InstrumentUID: uid, AssetUID: asset, InstrumentKind: kind, Quantity: decimal.NewFromInt(1),
			Amount: money.Money{Amount: decimal.NewFromInt(-100), Currency: "RUB"},
		}
	}
	b := &book{
		events: []ledger.Event{
			// бумагу «a» сначала покупали по старому инструменту, потом по новому.
			buy("a-old", "a", ledger.InstrumentShare, 2),
			buy("a-new", "a", ledger.InstrumentShare, 5),
			// доллары.
			buy("usd-tom", "usd-asset", ledger.InstrumentCurrency, 3),
			// «b» нет в справочнике (брокер не нашёл).
			buy("b-uid", "b", ledger.InstrumentBond, 4),
		},
		cur: convert.Currencies{
			ByAsset:  map[string]string{"usd-asset": "USD"},
			Exchange: map[string]convert.CurrencyInstrument{"USD": {UID: "usd-tom", Nominal: decimal.NewFromInt(1)}},
		},
		currencies: []tinvest.Currency{{UID: "usd-tom", Name: "Доллар США", Ticker: "USD000UTSTOM"}},
		instruments: map[string]tinvest.Instrument{
			"a-old": {UID: "a-old", Ticker: "AOLD", Name: "Старое имя", Brand: tinvest.Brand{LogoName: "old.png", LogoBaseColor: "#000000"}},
			"a-new": {UID: "a-new", Ticker: "ANEW", Name: "Новое имя", Brand: tinvest.Brand{LogoName: "new.png", LogoBaseColor: "#e31d24"}},
		},
	}

	got := b.catalog("RUB")
	want := map[string]CatalogEntry{
		// по последней операции — новый инструмент.
		"a":   {Ticker: "ANEW", Name: "Новое имя", Logo: "new.png", Color: "#e31d24"},
		"USD": {Ticker: "USD", Name: "Доллар США"},
		"RUB": {Ticker: "RUB", Name: "Рубли"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for key, w := range want {
		if got[key] != w {
			t.Errorf("%s: got %+v, want %+v", key, got[key], w)
		}
	}
	if _, ok := got["b"]; ok {
		t.Errorf("b нет в справочнике, но попала в каталог: %+v", got["b"])
	}
}
