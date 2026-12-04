package load

import (
	"bytes"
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
	if err := l.SyncTargets(ctx, "acc1"); err != nil {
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
	if err := l.SyncTargets(ctx, "acc1"); err != nil {
		t.Fatal(err)
	}
	if len(transport.methods) != 0 {
		t.Errorf("второй раз: запросы %v", transport.methods)
	}
}

// SaveTargets: needSync — только если среди добавленных есть бумага, которую обычный Sync не обновляет:
// ни её, ни курс валюты её цены нет в книге и в целях до сохранения. Без сети.
func TestSaveTargetsNeedSync(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()

	raw, _ := json.Marshal(tinvest.Account{ID: "acc", Type: "ACCOUNT_TYPE_TINKOFF", Status: string(tinvest.AccountStatusOpen)})
	if err := st.SaveAccounts(ctx, []store.Account{{ID: "acc", Raw: raw}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePortfolios(ctx, []store.Portfolio{{AccountID: "acc", Raw: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	// "held" держим, "sold" купили и продали целиком; "yuan" купили за рубли, а на бирже он
	// торгуется в юанях: сам инструмент Sync обновляет, курс CNY книге не нужен.
	day := time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC)
	op := func(id, typ, uid, payment string) store.Operation {
		raw, _ := json.Marshal(tinvest.Operation{
			ID: id, State: "OPERATION_STATE_EXECUTED", Type: typ, Date: day, QuantityDone: "1",
			Payment:       tinvest.MoneyValue{Currency: "rub", Units: payment},
			InstrumentUID: uid, AssetUID: uid + "-key", InstrumentKind: "INSTRUMENT_TYPE_SHARE", InstrumentType: "share",
		})
		return store.Operation{AccountID: "acc", ID: id, Date: day, Raw: raw}
	}
	if err := st.SaveOperations(ctx, []store.Operation{
		op("1", "OPERATION_TYPE_BUY", "held", "-100"),
		op("2", "OPERATION_TYPE_BUY", "sold", "-100"),
		op("3", "OPERATION_TYPE_SELL", "sold", "110"),
		op("4", "OPERATION_TYPE_BUY", "yuan", "-100"),
	}); err != nil {
		t.Fatal(err)
	}
	cny := tinvest.Currency{UID: "cny-tom", Ticker: "CNYRUB_TOM", ClassCode: "CETS", IsoCurrencyName: "cny", Nominal: tinvest.MoneyValue{Currency: "cny", Units: "1"}}
	if err := saveInstrumentsOf(ctx, st, kindCurrency, []tinvest.Currency{cny}, func(c tinvest.Currency) string { return c.UID }, now); err != nil {
		t.Fatal(err)
	}
	share := func(uid, currency string) store.ExchangeItem {
		raw, _ := json.Marshal(tinvest.Share{UID: uid, AssetUID: uid + "-key", Ticker: uid, Lot: 1, Currency: currency})
		return store.ExchangeItem{UID: uid, Raw: raw, FetchedAt: now}
	}
	if err := st.ReplaceExchange(ctx, ExchangeShare, []store.ExchangeItem{
		share("held", "rub"), share("sold", "rub"), share("other", "rub"), share("fresh", "rub"), share("yuan", "cny"),
	}); err != nil {
		t.Fatal(err)
	}
	// "other" — цель другого счёта: её свечи обновляет Sync.
	if err := st.SaveTargets(ctx, "acc2", []store.Target{{Key: "other-key", UID: "other", Weight: "100"}}); err != nil {
		t.Fatal(err)
	}
	l := New(st, "RUB", logger)

	target := func(uid, weight string) Target { return Target{Key: uid + "-key", UID: uid, Weight: weight} }
	save := func(name string, want bool, targets ...Target) {
		t.Helper()
		needSync, err := l.SaveTargets(ctx, "acc", targets)
		if err != nil {
			t.Fatal(err)
		}
		if needSync != want {
			t.Errorf("%s: needSync %v, want %v", name, needSync, want)
		}
		rows, err := st.Targets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, row := range rows {
			if row.AccountID == "acc" {
				got = append(got, row.UID+" "+row.Weight)
			}
		}
		var saved []string
		for _, t := range targets {
			saved = append(saved, t.UID+" "+t.Weight)
		}
		if !slices.Equal(got, saved) {
			t.Errorf("%s: сохранено %v, want %v", name, got, saved)
		}
	}
	save("из операций, в том числе проданная", false, target("held", "50"), target("sold", "50"))
	save("цель другого счёта", false, target("held", "40"), target("sold", "40"), target("other", "20"))
	save("доли и порядок", false, target("other", "30"), target("held", "30"), target("sold", "40"))
	save("удаление", false, target("other", "50"), target("held", "50"))
	save("новая", true, target("other", "40"), target("held", "40"), target("fresh", "20"))
	save("удалили новую", false, target("other", "50"), target("held", "50"))
	save("вернули новую", true, target("other", "40"), target("held", "40"), target("fresh", "20"))
	save("курс валюты не обновляется", true, target("other", "40"), target("held", "30"), target("fresh", "20"), target("yuan", "10"))
}

// Проверка «знакомой бумаги» не удалась: цели всё равно сохраняются, needSync = true, в логе Warn с ошибкой.
// Книга не читается без счетов; справочник биржи — если карточка добавленной бумаги битая.
func TestSaveTargetsCheckFailed(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(ctx context.Context, st *store.Store) error
		want    string
	}{
		{"книга", func(context.Context, *store.Store) error { return nil }, "no supported accounts"},
		{"справочник биржи", func(ctx context.Context, st *store.Store) error {
			raw, _ := json.Marshal(tinvest.Account{ID: "acc", Type: "ACCOUNT_TYPE_TINKOFF", Status: string(tinvest.AccountStatusOpen)})
			if err := st.SaveAccounts(ctx, []store.Account{{ID: "acc", Raw: raw}}); err != nil {
				return err
			}
			if err := st.SavePortfolios(ctx, []store.Portfolio{{AccountID: "acc", Raw: []byte(`{}`)}}); err != nil {
				return err
			}
			// SBER куплен: uid знаком, проверка доходит до карточки справочника, а она битая.
			day := time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC)
			op, _ := json.Marshal(tinvest.Operation{
				ID: "1", State: "OPERATION_STATE_EXECUTED", Type: "OPERATION_TYPE_BUY", Date: day, QuantityDone: "1",
				Payment:       tinvest.MoneyValue{Currency: "rub", Units: "-100"},
				InstrumentUID: "sber", AssetUID: "sber-key", InstrumentKind: "INSTRUMENT_TYPE_SHARE", InstrumentType: "share",
			})
			if err := st.SaveOperations(ctx, []store.Operation{{AccountID: "acc", ID: "1", Date: day, Raw: op}}); err != nil {
				return err
			}
			return st.ReplaceExchange(ctx, ExchangeShare, []store.ExchangeItem{{UID: "sber", Raw: []byte(`{`), FetchedAt: time.Now()}})
		}, "unmarshal share sber"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if err := c.prepare(ctx, st); err != nil {
				t.Fatal(err)
			}
			l := New(st, "RUB", logger)

			needSync, err := l.SaveTargets(ctx, "acc", []Target{{Key: "sber-key", UID: "sber", Weight: "100"}})
			if err != nil || !needSync {
				t.Errorf("needSync %v, err %v; want true, nil", needSync, err)
			}
			rows, err := st.Targets(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].UID != "sber" {
				t.Errorf("сохранено %+v, want цель sber", rows)
			}
			out := logs.String()
			if !strings.Contains(out, `level=WARN msg="targets check failed, sync needed"`) || !strings.Contains(out, c.want) {
				t.Errorf("в логе нет Warn с ошибкой %q:\n%s", c.want, out)
			}
		})
	}
}
