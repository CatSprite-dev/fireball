package load

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

func TestCandlePlanTargets(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	buy := ledger.Event{
		AccountID: "acc", OperationID: "1", Date: day(time.March, 2).Add(9 * time.Hour), OperationKind: ledger.KindBuy,
		Amount:        money.Money{Amount: decimal.NewFromInt(-300), Currency: "RUB"},
		InstrumentUID: "sber", AssetUID: "sber-key", InstrumentKind: ledger.InstrumentShare, Quantity: decimal.NewFromInt(1),
	}
	cur := convert.Currencies{Exchange: map[string]convert.CurrencyInstrument{
		"CNY": {UID: "cny-tom", Nominal: decimal.NewFromInt(1)},
		"USD": {UID: "usd-tom", Nominal: decimal.NewFromInt(1)},
	}}
	// Цели: SBER из книги, акция в юанях и облигация за рубли с номиналом в долларах — их в книге нет.
	b := &book{events: []ledger.Event{buy}, cur: cur,
		targets: map[string][]Target{"acc": {
			{Key: "sber-key", UID: "sber", Weight: "50"},
			{Key: "cny-key", UID: "cny-share", Weight: "25"},
			{Key: "bond-key", UID: "usd-bond", Weight: "25"},
		}},
		targetEntries: map[string]ExchangeEntry{
			"sber":      {UID: "sber", Key: "sber-key", Kind: ExchangeShare, Currency: "rub"},
			"cny-share": {UID: "cny-share", Key: "cny-key", Kind: ExchangeShare, Currency: "cny"},
			"usd-bond":  {UID: "usd-bond", Key: "bond-key", Kind: ExchangeBond, Currency: "rub", NominalCurrency: "usd"},
		},
	}
	now := day(time.November, 29).Add(15 * time.Hour)

	check := func(name string, syncedTo map[string]time.Time, want []string) {
		t.Helper()
		var got []string
		for _, r := range b.candlePlan("RUB", syncedTo, now) {
			got = append(got, r.UID+" "+r.From.Format(time.DateOnly))
		}
		if strings.Join(got, ", ") != strings.Join(want, ", ") {
			t.Errorf("%s:\n got %v\nwant %v", name, got, want)
		}
	}
	// SBER — с первой операции минус historyLead; новое из целей — только за 10 дней, вместе с курсами CNY и USD.
	check("ничего не качалось", nil, []string{
		"sber 2026-01-16",
		"cny-share 2026-11-19", "cny-tom 2026-11-19", "usd-bond 2026-11-19", "usd-tom 2026-11-19",
	})
	// уже скачанное продолжается от synced_to, как у бумаг книги.
	check("юаневую акцию качали", map[string]time.Time{"cny-share": day(time.November, 27)}, []string{
		"sber 2026-01-16",
		"cny-share 2026-11-26", "cny-tom 2026-11-19", "usd-bond 2026-11-19", "usd-tom 2026-11-19",
	})
}

func TestSyncTargets(t *testing.T) {
	var mu sync.Mutex
	var candles []string
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		body := "png"
		if strings.HasSuffix(r.URL.Path, "/GetCandles") {
			var req struct {
				InstrumentID string    `json:"instrumentId"`
				From         time.Time `json:"from"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode: %v", err)
			}
			mu.Lock()
			candles = append(candles, req.InstrumentID+" "+series.Day(req.From).Format(time.DateOnly))
			mu.Unlock()
			body = `{"candles":[]}`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}}
	saved := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = saved })

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()

	// юань — биржевой инструмент CNYRUB_TOM, как в справочнике валют брокера.
	cny := tinvest.Currency{UID: "cny-tom", Ticker: "CNYRUB_TOM", ClassCode: "CETS", IsoCurrencyName: "cny", Nominal: tinvest.MoneyValue{Currency: "cny", Units: "1"}}
	if err := saveInstrumentsOf(ctx, st, kindCurrency, []tinvest.Currency{cny}, func(c tinvest.Currency) string { return c.UID }, now); err != nil {
		t.Fatal(err)
	}
	share := func(uid, currency, logo string) store.ExchangeItem {
		raw, _ := json.Marshal(tinvest.Share{UID: uid, AssetUID: uid + "-key", Ticker: uid, Lot: 1, Currency: currency, Brand: tinvest.Brand{LogoName: logo}})
		return store.ExchangeItem{UID: uid, Raw: raw, FetchedAt: now}
	}
	if err := st.ReplaceExchange(ctx, ExchangeShare, []store.ExchangeItem{
		share("sber", "rub", "sber.png"), share("cny-share", "cny", "cny.png"), share("other", "rub", "other.png"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveTargets(ctx, "acc1", []store.Target{{Key: "sber-key", UID: "sber", Weight: "50"}, {Key: "cny-share-key", UID: "cny-share", Weight: "50"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveTargets(ctx, "acc2", []store.Target{{Key: "other-key", UID: "other", Weight: "100"}}); err != nil {
		t.Fatal(err)
	}
	l := New(st, "RUB", logger)
	// счета с целями — из базы, каждый один раз.
	if ids, err := l.TargetAccounts(ctx); err != nil || !slices.Equal(ids, []string{"acc1", "acc2"}) {
		t.Errorf("TargetAccounts = %v, %v; want [acc1 acc2]", ids, err)
	}
	// свечи и логотип SBER уже есть: SyncTargets их не трогает.
	if err := st.SaveSyncStates(ctx, []store.SyncState{{Source: candlesSource, Key: "sber", SyncedTo: "2026-11-01"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveLogos(ctx, []store.Logo{{Name: "sber.png", Image: []byte("png"), FetchedAt: now}}); err != nil {
		t.Fatal(err)
	}

	l.UseToken("token")
	if err := l.SyncTargets(ctx, "acc1", nil); err != nil {
		t.Fatal(err)
	}

	from := series.Day(now).AddDate(0, 0, -targetHistory).Format(time.DateOnly)
	slices.Sort(candles)
	if want := []string{"cny-share " + from, "cny-tom " + from}; strings.Join(candles, ", ") != strings.Join(want, ", ") {
		t.Errorf("свечи %v, want %v", candles, want)
	}
	// только недостающее: ни остальных шагов Sync, ни целей другого счёта.
	var other []string
	for _, m := range transport.methods {
		if m != "GetCandles" {
			other = append(other, m)
		}
	}
	if strings.Join(other, " ") != "cnyx160.png" {
		t.Errorf("кроме свечей запрошено %v, want только логотип cny", other)
	}

	// второй раз докачивать нечего.
	transport.methods, candles = nil, nil
	if err := l.SyncTargets(ctx, "acc1", nil); err != nil {
		t.Fatal(err)
	}
	if len(transport.methods) != 0 {
		t.Errorf("второй раз: запросы %v", transport.methods)
	}
}

func TestSyncTargetsAdded(t *testing.T) {
	var mu sync.Mutex
	var candles []string
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		var req struct {
			InstrumentID string    `json:"instrumentId"`
			From         time.Time `json:"from"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
		}
		mu.Lock()
		candles = append(candles, req.InstrumentID+" "+series.Day(req.From).Format(time.DateOnly))
		mu.Unlock()
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"candles":[]}`)), Header: http.Header{}}, nil
	}}
	saved := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = saved })

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	today := series.Day(time.Now())
	date := func(d time.Time) string { return d.Format(time.DateOnly) }

	// "yuan" торгуется в юанях: курс — биржевой инструмент CNYRUB_TOM.
	cny := tinvest.Currency{UID: "cny-tom", Ticker: "CNYRUB_TOM", ClassCode: "CETS", IsoCurrencyName: "cny", Nominal: tinvest.MoneyValue{Currency: "cny", Units: "1"}}
	if err := saveInstrumentsOf(ctx, st, kindCurrency, []tinvest.Currency{cny}, func(c tinvest.Currency) string { return c.UID }, time.Now()); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(tinvest.Share{UID: "yuan", AssetUID: "yuan-key", Ticker: "YUAN", Lot: 1, Currency: "cny"})
	if err := st.ReplaceExchange(ctx, ExchangeShare, []store.ExchangeItem{{UID: "yuan", Raw: raw, FetchedAt: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	// "kept" уже в целях; "month" и "yuan" убрали месяц назад, "today" — сегодня утром, "fresh" не качали никогда.
	if err := st.SaveTargets(ctx, "acc", []store.Target{{Key: "kept-key", UID: "kept", Weight: "100"}}); err != nil {
		t.Fatal(err)
	}
	month := today.AddDate(0, -1, 0)
	if err := st.SaveSyncStates(ctx, []store.SyncState{
		{Source: candlesSource, Key: "kept", SyncedTo: date(today.AddDate(0, 0, -3))},
		{Source: candlesSource, Key: "month", SyncedTo: date(month)},
		{Source: candlesSource, Key: "today", SyncedTo: date(today)},
		{Source: candlesSource, Key: "yuan", SyncedTo: date(month)},
		{Source: candlesSource, Key: "cny-tom", SyncedTo: date(month)},
	}); err != nil {
		t.Fatal(err)
	}
	l := New(st, "RUB", logger)
	l.UseToken("token")

	save := func(name string, targets []Target, wantAdded, wantCandles []string) {
		t.Helper()
		added, err := l.SaveTargets(ctx, "acc", targets)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(added, wantAdded) {
			t.Errorf("%s: добавлены %v, want %v", name, added, wantAdded)
		}
		candles = nil
		if err := l.SyncTargets(ctx, "acc", added); err != nil {
			t.Fatal(err)
		}
		slices.Sort(candles)
		if strings.Join(candles, ", ") != strings.Join(wantCandles, ", ") {
			t.Errorf("%s: свечи %v, want %v", name, candles, wantCandles)
		}
	}
	kept := Target{Key: "kept-key", UID: "kept", Weight: "40"}
	all := []Target{kept, {Key: "fresh-key", UID: "fresh", Weight: "20"},
		{Key: "month-key", UID: "month", Weight: "20"}, {Key: "today-key", UID: "today", Weight: "10"},
		{Key: "yuan-key", UID: "yuan", Weight: "10"}}
	// новая без свечей — за targetHistory дней; вернувшиеся — от synced_to (с днём запаса) по сегодня,
	// сегодняшняя свеча перекачивается, у юаневой — вместе с курсом CNY; "kept" уже была в целях —
	// её обновит обычный Sync.
	save("добавлены", all, []string{"fresh", "month", "today", "yuan"}, []string{
		"cny-tom " + date(month.AddDate(0, 0, -1)),
		"fresh " + date(recentStart(today)),
		"month " + date(month.AddDate(0, 0, -1)),
		"today " + date(today.AddDate(0, 0, -1)),
		"yuan " + date(month.AddDate(0, 0, -1)),
	})
	// поменялись доли и порядок у бывших целей — запросов нет.
	all[0].Weight, all[1].Weight = "30", "30"
	all[2], all[3] = all[3], all[2]
	save("доли", all, nil, nil)
}
