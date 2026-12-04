package load

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

func TestReadBondCurrencies(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	raw := func(b tinvest.Bond) []byte { r, _ := json.Marshal(b); return r }

	// «c»: старый инструмент снят с торгов, новый — в справочнике, юаневый номинал за рубли (как ОФЗ 33 CNY).
	// «u»: погашена — только карточка BondBy, номинал в долларах. «z»: нигде нет. «r»: рублёвая в справочнике.
	if err := st.ReplaceExchange(ctx, ExchangeBond, []store.ExchangeItem{
		{UID: "c-new", Raw: raw(tinvest.Bond{UID: "c-new", AssetUID: "c", Currency: "rub", Nominal: tinvest.MoneyValue{Currency: "cny", Units: "10000"}}), FetchedAt: now},
		{UID: "r-1", Raw: raw(tinvest.Bond{UID: "r-1", AssetUID: "r", Currency: "rub", Nominal: tinvest.MoneyValue{Currency: "rub", Units: "1000"}}), FetchedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveBondCards(ctx, []store.BondCard{
		{UID: "u-1", Raw: raw(tinvest.Bond{UID: "u-1", Nominal: tinvest.MoneyValue{Currency: "usd", Units: "0"}}), FetchedAt: now},
		{UID: "z-1", FetchedAt: now, NotFound: true},
	}); err != nil {
		t.Fatal(err)
	}
	event := func(asset, uid string, day int, kind ledger.InstrumentKind) ledger.Event {
		return ledger.Event{AccountID: "acc", OperationID: uid, Date: time.Date(2026, time.March, day, 12, 0, 0, 0, time.UTC),
			OperationKind: ledger.KindBuy, AssetUID: asset, InstrumentUID: uid, InstrumentKind: kind, Quantity: decimal.NewFromInt(1),
			Amount: money.Money{Amount: decimal.NewFromInt(-1), Currency: "RUB"}}
	}
	events := []ledger.Event{
		event("c", "c-old", 2, ledger.InstrumentBond), event("c", "c-new", 3, ledger.InstrumentBond),
		event("u", "u-1", 2, ledger.InstrumentBond), event("z", "z-1", 2, ledger.InstrumentBond),
		event("r", "r-1", 2, ledger.InstrumentBond), event("s", "s-1", 2, ledger.InstrumentShare),
	}

	got, err := New(st, "RUB", logger).readBondCurrencies(ctx, events, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"c": "CNY", "u": "USD", "r": "RUB"}
	if len(got) != len(want) {
		t.Fatalf("валюты %v, want %v", got, want)
	}
	for key, code := range want {
		if got[key] != code {
			t.Errorf("%s: %q, want %q", key, got[key], code)
		}
	}
}

func TestDownloadBondCards(t *testing.T) {
	// BondBy: «m» — погашенная, брокер её знает (номинал в долларах); «gone-…» — брокер не находит, 404 с кодом 50002.
	// запросы идут одновременно: bodies — под mu.
	var mu sync.Mutex
	var bodies []string
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		if strings.Contains(string(body), "gone") {
			return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader(`{"code":5,"message":"Instrument not found","description":"50002"}`))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(`{"instrument":{"uid":"m-1","assetUid":"m","ticker":"RU000A103HT3","nominal":{"currency":"usd","units":"0","nano":0}}}`))}, nil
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
	l := New(st, "RUB", logger)
	l.UseToken("token")

	// В книге три облигации: «r» — валюта уже известна из справочника, её не запрашиваем;
	// «m» — погашена, нет в справочнике; «gone» — брокер её не знает.
	event := func(asset, uid string) ledger.Event {
		return ledger.Event{AccountID: "acc", OperationID: uid, Date: time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC),
			OperationKind: ledger.KindBuy, AssetUID: asset, InstrumentUID: uid, InstrumentKind: ledger.InstrumentBond, Quantity: decimal.NewFromInt(1),
			Amount: money.Money{Amount: decimal.NewFromInt(-1), Currency: "RUB"}}
	}
	events := []ledger.Event{event("r", "r-1"), event("m", "m-1"), event("gone", "gone-1")}
	sync := func(now time.Time) []string {
		t.Helper()
		currencies, err := l.readBondCurrencies(ctx, events, nil)
		if err != nil {
			t.Fatal(err)
		}
		currencies["r"] = "RUB"
		bodies = nil
		transport.methods = nil
		if err := l.downloadBondCards(ctx, &book{events: events, bondCurrencies: currencies}, now); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, b := range bodies {
			var req struct{ ID string }
			json.Unmarshal([]byte(b), &req)
			ids = append(ids, req.ID)
		}
		sort.Strings(ids)
		return ids
	}
	first := time.Date(2026, time.November, 30, 10, 0, 0, 0, time.UTC)

	// первый Sync: запрошены обе облигации без валюты, «r» — нет.
	if got := sync(first); strings.Join(got, " ") != "gone-1 m-1" {
		t.Errorf("первый Sync: запросы %v, want gone-1 m-1", got)
	}
	for _, m := range transport.methods {
		if m != "BondBy" {
			t.Errorf("вызван %s, want только BondBy", m)
		}
	}
	// карточка «m» сохранена: валюта номинала теперь известна.
	currencies, err := l.readBondCurrencies(ctx, events, nil)
	if err != nil || currencies["m"] != "USD" {
		t.Errorf("валюта «m» = %q, %v; want USD", currencies["m"], err)
	}

	// через 29 дней: найденная не запрашивается, «не найдено» — ещё рано.
	if got := sync(first.Add(29 * 24 * time.Hour)); len(got) != 0 {
		t.Errorf("через 29 дней: запросы %v, want ни одного", got)
	}
	// через 30 дней «не найдено» спрашивается снова; найденная — по-прежнему нет.
	if got := sync(first.Add(30 * 24 * time.Hour)); strings.Join(got, " ") != "gone-1" {
		t.Errorf("через 30 дней: запросы %v, want gone-1", got)
	}
}
