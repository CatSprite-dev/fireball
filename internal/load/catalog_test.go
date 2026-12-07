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

// Бумаги «b» нет в справочнике: имя — поле name её последней сделки, комиссия после неё с другим
// именем его не перебивает. «d» без сделок: имя из последней операции с именем (выплата), а не из
// налога без имени после неё. У «a» запись в каталоге есть, имени из операций нет. У «c» имён нет — и записи нет.
func TestOperationNames(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 12, 0, 0, 0, time.UTC) }
	event := func(id string, kind ledger.OperationKind, asset string, d int) ledger.Event {
		return ledger.Event{
			AccountID: "acc", OperationID: id, Date: day(d), OperationKind: kind,
			InstrumentUID: asset + "-uid", AssetUID: asset, InstrumentKind: ledger.InstrumentETF,
		}
	}
	b := &book{
		events: []ledger.Event{
			event("1", ledger.KindBuy, "b", 2),
			event("4", ledger.KindBuy, "a", 3),
			event("5", ledger.KindBuy, "c", 4),
			event("2", ledger.KindSell, "b", 5),
			event("3", ledger.KindFee, "b", 5),
			event("6", ledger.KindDividend, "d", 6),
			event("7", ledger.KindDividend, "d", 7),
			event("8", ledger.KindTax, "d", 7),
		},
		names: map[string]string{
			"1": "Старое имя фонда",
			"2": "Российские облигации",
			"3": "Имя в комиссии",
			"4": "Акция А",
			"6": "Старое имя D",
			"7": "Бумага D",
		},
	}
	got := b.operationNames(map[string]CatalogEntry{"a": {Ticker: "A", Name: "А"}})
	want := map[string]string{"b": "Российские облигации", "d": "Бумага D"}
	if len(got) != len(want) || got["b"] != want["b"] || got["d"] != want["d"] {
		t.Errorf("got %v, want %v", got, want)
	}
}
