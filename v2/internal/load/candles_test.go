package load

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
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
)

func TestCandleUIDsAndRequests(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	event := func(kind ledger.OperationKind, date time.Time, currency string) ledger.Event {
		return ledger.Event{
			AccountID:     "acc",
			OperationID:   date.Format(time.DateOnly),
			Date:          date.Add(9 * time.Hour),
			OperationKind: kind,
			Amount:        money.Money{Amount: decimal.NewFromInt(-100), Currency: currency},
		}
	}
	deposit := event(ledger.KindDeposit, day(time.March, 2), "RUB")
	deposit.Amount.Amount = decimal.NewFromInt(1000)
	buy := event(ledger.KindBuy, day(time.March, 5), "USD")
	buy.InstrumentUID, buy.AssetUID, buy.InstrumentKind, buy.Quantity = "a-old", "a", ledger.InstrumentShare, decimal.NewFromInt(1)
	more := event(ledger.KindBuy, day(time.April, 1), "RUB")
	more.InstrumentUID, more.AssetUID, more.InstrumentKind, more.Quantity = "a-new", "a", ledger.InstrumentShare, decimal.NewFromInt(1)
	events := []ledger.Event{deposit, buy, more}

	cur := convert.Currencies{Exchange: map[string]convert.CurrencyInstrument{
		"USD": {UID: "usd-tom", Nominal: decimal.NewFromInt(1)},
		"EUR": {UID: "eur-tom", Nominal: decimal.NewFromInt(1)},
	}}
	// бумагу «a» уже качали по 10 апреля, остальное — ни разу.
	syncedTo := map[string]time.Time{"a-new": day(time.April, 10)}

	b := &book{events: events, cur: cur, indexUIDs: map[string]string{"MCFTR": "mcftr"}}

	// первая операция 2 марта: новое качается с 2 марта минус historyLead дней; a-new — с 9 апреля.
	// EUR не нужна — её нет в событиях.
	first := ledger.FirstDay(b.events)
	if !first.Equal(day(time.March, 2)) {
		t.Fatalf("FirstDay = %s, want 2026-03-02", first.Format(time.DateOnly))
	}
	got := candleRequests(b.candleUIDs("RUB"), first.AddDate(0, 0, -historyLead), syncedTo)

	start := day(time.January, 16)
	want := []candleRequest{
		{UID: "a-new", From: day(time.April, 9)},
		{UID: "a-old", From: start},
		{UID: "mcftr", From: start},
		{UID: "usd-tom", From: start},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].UID != want[i].UID || !got[i].From.Equal(want[i].From) {
			t.Errorf("#%d: got %s %s, want %s %s", i, got[i].UID, got[i].From.Format(time.DateOnly), want[i].UID, want[i].From.Format(time.DateOnly))
		}
	}

	if got := ledger.FirstDay(nil); !got.IsZero() {
		t.Errorf("без операций: FirstDay = %s, want zero", got)
	}
}

// downloadCandles качает инструменты одновременно: брокер ждёт, пока придут хотя бы 2 запроса разом.
// Ошибка по одному инструменту не останавливает остальные: их свечи и sync_state записаны,
// в результате — ошибка этого инструмента.
func TestDownloadCandlesConcurrent(t *testing.T) {
	var mu sync.Mutex
	inFlight := 0
	together := make(chan struct{})
	var closeOnce sync.Once
	sequential := false
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		var req struct {
			InstrumentID string `json:"instrumentId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
		}
		mu.Lock()
		inFlight++
		if inFlight >= 2 {
			closeOnce.Do(func() { close(together) })
		}
		mu.Unlock()
		select {
		case <-together:
		case <-time.After(2 * time.Second):
			mu.Lock()
			sequential = true
			mu.Unlock()
		}
		mu.Lock()
		inFlight--
		mu.Unlock()

		status, body := http.StatusOK, `{"candles":[{"time":"2026-12-01T00:00:00Z"},{"time":"2026-12-02T00:00:00Z"}]}`
		if req.InstrumentID == "bad" {
			status, body = http.StatusBadRequest, `{"code":3,"message":"invalid argument","description":"30008"}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}}

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	l := New(st, "RUB", logger)
	useTransport(l, transport)

	now := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	from := time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)
	uids := []string{"a", "b", "bad", "c", "d"}
	var requests []candleRequest
	for _, uid := range uids {
		requests = append(requests, candleRequest{UID: uid, From: from})
	}
	err = l.downloadCandles(ctx, requests, now)
	if err == nil || !strings.HasPrefix(err.Error(), "candles bad: ") {
		t.Errorf("ошибка %v, want ошибку инструмента bad", err)
	}
	if sequential {
		t.Error("запросы шли по одному: 2 разом так и не пришли")
	}

	syncedTo, err := l.candlesSyncedTo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range uids {
		rows, err := st.Candles(ctx, uid, "2026-12-01", "2026-12-03")
		if err != nil {
			t.Fatal(err)
		}
		_, synced := syncedTo[uid]
		if uid == "bad" {
			if len(rows) != 0 || synced {
				t.Errorf("bad: свечей %d, sync_state %v; want ничего", len(rows), synced)
			}
			continue
		}
		if len(rows) != 2 || !synced || !syncedTo[uid].Equal(series.Day(now)) {
			t.Errorf("%s: свечей %d, sync_state %v %v; want 2 и %s", uid, len(rows), synced, syncedTo[uid], series.Day(now))
		}
	}
}
