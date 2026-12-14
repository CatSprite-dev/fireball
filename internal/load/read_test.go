package load

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

func TestReadUSDPriceAtHistoryStart(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	marshal := func(v any) []byte {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	account := tinvest.Account{ID: "acc", Type: "ACCOUNT_TYPE_TINKOFF", Status: string(tinvest.AccountStatusOpen)}
	if err := st.SaveAccounts(ctx, []store.Account{{ID: account.ID, Raw: marshal(account)}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePortfolios(ctx, []store.Portfolio{{AccountID: account.ID, Raw: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}

	share := tinvest.Instrument{UID: "489af134-061d-4424-b51c-d942429fc7fb", Currency: "usd"}
	usd := tinvest.Currency{
		UID: "a22a1263-8e1b-4546-a1aa-416463f104d3", Ticker: "USD000UTSTOM", ClassCode: "CETS", IsoCurrencyName: "usd",
		Nominal: tinvest.MoneyValue{Currency: "usd", Units: "1"},
	}
	buyDay := time.Date(2020, time.February, 14, 0, 0, 0, 0, time.UTC)
	buy := tinvest.Operation{
		ID: "buy", State: "OPERATION_STATE_EXECUTED", Type: "OPERATION_TYPE_BUY", Date: buyDay.Add(10 * time.Hour),
		InstrumentUID: share.UID, AssetUID: "share", InstrumentKind: "INSTRUMENT_TYPE_SHARE", InstrumentType: "share",
		Payment: tinvest.MoneyValue{Currency: "usd", Units: "-32"}, QuantityDone: "1",
	}
	if err := st.SaveOperations(ctx, []store.Operation{{AccountID: account.ID, ID: buy.ID, Date: buy.Date, Raw: marshal(buy)}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveInstruments(ctx, []store.Instrument{
		{UID: share.UID, Kind: kindInstrument, Raw: marshal(share), FetchedAt: buyDay},
		{UID: usd.UID, Kind: kindCurrency, Raw: marshal(usd), FetchedAt: buyDay},
	}); err != nil {
		t.Fatal(err)
	}

	candle := func(uid string, day time.Time, close tinvest.Quotation) store.Candle {
		return store.Candle{UID: uid, Day: series.Day(day).Format(time.DateOnly), Raw: marshal(tinvest.Candle{Time: day, Close: close})}
	}
	// 31 декабря — ровно за 45 дней до покупки. Курс предыдущего торгового дня уже есть в базе.
	windowStart := time.Date(2019, time.December, 31, 0, 0, 0, 0, time.UTC)
	if err := st.SaveCandles(ctx, []store.Candle{
		candle(share.UID, windowStart, tinvest.Quotation{Units: "32", Nano: 10_000_000}),
		candle(usd.UID, windowStart.AddDate(0, 0, -1), tinvest.Quotation{Units: "61", Nano: 985_000_000}),
		candle(usd.UID, time.Date(2020, time.January, 3, 0, 0, 0, 0, time.UTC), tinvest.Quotation{Units: "62", Nano: 100_000_000}),
		candle(usd.UID, buyDay, tinvest.Quotation{Units: "63"}),
		candle(share.UID, buyDay, tinvest.Quotation{Units: "33"}),
	}); err != nil {
		t.Fatal(err)
	}

	d, err := New(st, "RUB", logger).Read(ctx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	price, ok := d.Market.Prices[buy.AssetUID].At(buyDay)
	if !ok || !price.Date.Equal(buyDay) || !price.Value.Equal(decimal.NewFromInt(2079)) {
		t.Errorf("цена в день покупки: got %+v (ok=%v), want 2079 RUB на %s", price, ok, buyDay.Format(time.DateOnly))
	}
}

func TestReadHistoricalWindowAtFirstValuation(t *testing.T) {
	buy := time.Date(2020, time.February, 14, 0, 0, 0, 0, time.UTC)
	start := buy.AddDate(0, 0, -45)
	first, hole, last := start.AddDate(0, 0, 2), start.AddDate(0, 0, 3), start.AddDate(0, 0, 4)
	next := buy.AddDate(0, 0, 1)
	for _, tt := range []struct {
		name   string
		sparse bool
		late   bool
	}{
		{name: "sparse_reserve", sparse: true},
		{name: "empty_reserve"},
		{name: "required_points_only_after_valuation", late: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			raw := func(v any) []byte {
				t.Helper()
				data, err := json.Marshal(v)
				check(err)
				return data
			}
			quote := func(v int64) tinvest.Quotation { return tinvest.Quotation{Units: strconv.FormatInt(v, 10)} }
			check(st.SaveAccounts(ctx, []store.Account{{ID: "acc", Raw: raw(tinvest.Account{
				ID: "acc", Type: "ACCOUNT_TYPE_TINKOFF", Status: string(tinvest.AccountStatusOpen),
			})}}))
			check(st.SavePortfolios(ctx, []store.Portfolio{{AccountID: "acc", Raw: []byte(`{}`)}}))

			instruments := []struct {
				uid, priceCurrency string
				kind               ledger.InstrumentKind
				close              int64
			}{
				{"share", "rub", ledger.InstrumentShare, 110},
				{"share-usd", "usd", ledger.InstrumentShare, 11},
				{"etf", "rub", ledger.InstrumentETF, 112},
				{"option", "rub", ledger.InstrumentOption, 113},
				{"other", "rub", ledger.InstrumentOther, 114},
				{"futures", "rub", ledger.InstrumentFutures, 0},
				{"bond-rub", "rub", ledger.InstrumentBond, 98},
				{"bond-usd", "rub", ledger.InstrumentBond, 98},
				{"eur-tom", "rub", ledger.InstrumentCurrency, 80},
			}
			var ops []store.Operation
			var cards []store.Instrument
			var bonds []store.BondCard
			var candles []store.Candle
			var accrued []store.Accrued
			addCandle := func(uid string, day time.Time, close int64) {
				candles = append(candles, store.Candle{UID: uid, Day: day.Format(time.DateOnly), Raw: raw(tinvest.Candle{Time: day, Close: quote(close)})})
			}
			addAccrued := func(uid string, day time.Time, nominal, nkd int64) {
				accrued = append(accrued, store.Accrued{UID: uid, Day: day.Format(time.DateOnly), Raw: raw(tinvest.AccruedInterest{
					Date: day, Nominal: quote(nominal), Value: quote(nkd),
				})})
			}
			for _, c := range []tinvest.Currency{
				{UID: "usd-tom", Ticker: "USD000UTSTOM", ClassCode: "CETS", IsoCurrencyName: "usd", Nominal: tinvest.MoneyValue{Units: "1"}},
				{UID: "eur-tom", AssetUID: "eur-tom", Ticker: "EUR_RUB__TOM", ClassCode: "CETS", IsoCurrencyName: "eur", Nominal: tinvest.MoneyValue{Units: "1"}},
			} {
				cards = append(cards, store.Instrument{UID: c.UID, Kind: kindCurrency, Raw: raw(c), FetchedAt: buy})
			}
			cards = append(cards, store.Instrument{UID: "index", Kind: kindIndicative, Raw: raw(tinvest.Indicative{UID: "index", Ticker: "MCFTR"}), FetchedAt: buy})

			indexDay := buy
			if tt.sparse {
				addCandle("usd-tom", first, 62)
				addCandle("usd-tom", last, 63)
				addCandle("index", first, 999)
				indexDay = last
			} else {
				addCandle("usd-tom", buy, 63)
				if tt.late {
					indexDay = next
				}
			}
			addCandle("index", indexDay, 1000)
			for _, inst := range instruments {
				op := tinvest.Operation{
					ID: inst.uid, State: "OPERATION_STATE_EXECUTED", Type: "OPERATION_TYPE_BUY", Date: buy.Add(10 * time.Hour),
					InstrumentUID: inst.uid, AssetUID: inst.uid, InstrumentKind: "INSTRUMENT_TYPE_" + strings.ToUpper(string(inst.kind)),
					Payment: tinvest.MoneyValue{Currency: inst.priceCurrency, Units: "-100"}, QuantityDone: "2",
				}
				ops = append(ops, store.Operation{AccountID: "acc", ID: op.ID, Date: op.Date, Raw: raw(op)})
				if inst.kind == ledger.InstrumentFutures {
					continue
				}
				if inst.kind != ledger.InstrumentCurrency {
					cards = append(cards, store.Instrument{UID: inst.uid, Kind: kindInstrument,
						Raw: raw(tinvest.Instrument{UID: inst.uid, Currency: inst.priceCurrency}), FetchedAt: buy})
				}
				if tt.sparse {
					addCandle(inst.uid, first, inst.close-1)
					addCandle(inst.uid, last, inst.close)
				}
				switch {
				case tt.sparse && (inst.kind == ledger.InstrumentBond || inst.kind == ledger.InstrumentCurrency):
					// Оценка возьмёт последнюю точку из запаса.
				case !tt.sparse && !tt.late && inst.kind == ledger.InstrumentOption:
					// Для опциона в этом сценарии доступна только цена сделки.
				case tt.late && (inst.uid == "bond-rub" || inst.uid == "eur-tom"):
					addCandle(inst.uid, next, inst.close)
				default:
					addCandle(inst.uid, buy, inst.close)
				}
				if inst.kind == ledger.InstrumentBond {
					nominalCurrency := strings.TrimPrefix(inst.uid, "bond-")
					bonds = append(bonds, store.BondCard{UID: inst.uid, FetchedAt: buy,
						Raw: raw(tinvest.Bond{UID: inst.uid, Nominal: tinvest.MoneyValue{Currency: nominalCurrency, Units: "1000"}})})
					switch {
					case tt.sparse:
						addAccrued(inst.uid, first, 900, 8)
						addAccrued(inst.uid, last, 1000, 10)
					case tt.late && inst.uid == "bond-usd":
						addAccrued(inst.uid, next, 1000, 10)
					default:
						addAccrued(inst.uid, buy, 1000, 10)
					}
				}
			}
			// Наличие более старой свечи в SQLite не даёт цене выйти за границу окна Read.
			addCandle("share", start.AddDate(0, 0, -1), 777)
			check(st.SaveOperations(ctx, ops))
			check(st.SaveInstruments(ctx, cards))
			check(st.SaveBondCards(ctx, bonds))
			check(st.SaveCandles(ctx, candles))
			check(st.SaveAccrued(ctx, accrued))
			d, err := New(st, "RUB", logger).Read(ctx)
			check(err)

			assertPoint := func(label string, s series.Series, on, source time.Time, value int64) {
				t.Helper()
				p, ok := s.At(on)
				if !ok || !p.Date.Equal(source) || !p.Value.Equal(decimal.NewFromInt(value)) {
					t.Errorf("%s на %s: got %+v (%v), want %d от %s", label, on.Format(time.DateOnly), p, ok, value, source.Format(time.DateOnly))
				}
			}
			for name, s := range map[string]series.Series{
				"акция": d.Market.Prices["share"], "EUR/RUB": d.Market.Prices["EUR"], "номинал USD": d.Market.Bonds["bond-usd"].Nominal,
				"НКД RUB": d.Market.Bonds["bond-rub"].NKD, "индекс": d.Indexes["MCFTR"],
			} {
				if p, ok := s.At(start); ok {
					t.Errorf("%s: неожиданная точка в начале окна: %+v", name, p)
				}
				if !tt.sparse {
					if p, ok := s.At(buy.AddDate(0, 0, -1)); ok {
						t.Errorf("%s: неожиданная точка до покупки: %+v", name, p)
					}
				}
			}
			if tt.sparse {
				assertPoint("акция", d.Market.Prices["share"], hole, first, 109)
				assertPoint("акция USD", d.Market.Prices["share-usd"], hole, first, 620)
				assertPoint("EUR/RUB", d.Market.Prices["EUR"], hole, first, 79)
				assertPoint("номинал USD", d.Market.Bonds["bond-usd"].Nominal, hole, first, 55800)
				assertPoint("НКД RUB", d.Market.Bonds["bond-rub"].NKD, hole, first, 8)
				assertPoint("индекс", d.Indexes["MCFTR"], hole, first, 999)
			}
			assertPoint("индекс", d.Indexes["MCFTR"], indexDay, indexDay, 1000)
			if tt.late {
				if p, ok := d.Indexes["MCFTR"].At(buy); ok {
					t.Errorf("индекс на дату оценки: неожиданное значение %+v", p)
				}
				assertPoint("EUR/RUB", d.Market.Prices["EUR"], next, next, 80)
				assertPoint("цена облигации RUB, %", d.Market.Prices["bond-rub"], next, next, 98)
				assertPoint("номинал USD", d.Market.Bonds["bond-usd"].Nominal, next, next, 63000)
			} else {
				assertPoint("индекс", d.Indexes["MCFTR"], buy, indexDay, 1000)
			}

			var wantGaps []snapshot.Gap
			type valuation struct{ value, nkd int64 }
			want := map[string]valuation{
				"share": {220, 0}, "share-usd": {1386, 0}, "etf": {224, 0}, "option": {226, 0}, "other": {228, 0},
				"futures": {0, 0}, "bond-rub": {1980, 10}, "bond-usd": {124740, 630}, "EUR": {160, 0}, "USD": {-6300, 0},
			}
			switch {
			case tt.late:
				for _, key := range []string{"EUR", "bond-rub", "bond-usd"} {
					wantGaps = append(wantGaps, snapshot.Gap{Key: key, From: buy, To: buy})
					delete(want, key)
				}
			case !tt.sparse:
				want["option"] = valuation{100, 0}
			}
			positions := ledger.ByInstrument(d.Portfolio.Events, d.Portfolio.Currencies.ByAsset)
			rows, gaps := snapshot.Build(positions, d.Market.Prices, d.Market.Bonds, nil, "RUB", start, buy)
			if !slices.Equal(gaps, wantGaps) {
				t.Errorf("пропуски: got %+v, want %+v", gaps, wantGaps)
			}
			for _, row := range rows {
				expected, ok := want[row.Key]
				if !ok || !row.Date.Equal(buy) || !row.Value.Equal(decimal.NewFromInt(expected.value)) || !row.NKD.Equal(decimal.NewFromInt(expected.nkd)) {
					t.Errorf("оценка %s: got %+v, want стоимость %d и НКД %d на %s", row.Key, row, expected.value, expected.nkd, buy.Format(time.DateOnly))
				}
				delete(want, row.Key)
			}
			if len(want) > 0 {
				t.Errorf("нет оценок: %v", want)
			}
		})
	}
}
