package load

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// fakeTransport подменяет сеть клиента tinvest: запоминает вызванные методы и отвечает respond.
type fakeTransport struct {
	mu      sync.Mutex
	methods []string
	respond func(*http.Request) (*http.Response, error)
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.methods = append(f.methods, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
	f.mu.Unlock()
	return f.respond(r)
}

func syncWith(t *testing.T, transport *fakeTransport) ([]string, error) {
	t.Helper()
	saved := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = saved })

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	l := New(st, "RUB", logger)
	l.UseToken("token")
	err = l.Sync(ctx, false)
	return transport.methods, err
}

func TestSyncWithoutToken(t *testing.T) {
	transport := &fakeTransport{respond: func(*http.Request) (*http.Response, error) {
		return nil, errors.New("сеть не должна вызываться")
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
	if l.Connected() {
		t.Fatal("без токена Connected = true")
	}
	if err := l.Sync(ctx, false); !errors.Is(err, ErrNoToken) {
		t.Fatalf("err = %v, want ErrNoToken", err)
	}
	if len(transport.methods) != 0 {
		t.Errorf("без токена были запросы: %v", transport.methods)
	}
}

func TestSyncStopsWithoutNetwork(t *testing.T) {
	offline := errors.New("dial tcp: network is unreachable")
	methods, err := syncWith(t, &fakeTransport{respond: func(*http.Request) (*http.Response, error) { return nil, offline }})

	if err == nil || !errors.Is(err, offline) || !strings.Contains(err.Error(), "broker unreachable") {
		t.Fatalf("err = %v, want broker unreachable wrapping the network error", err)
	}
	// клиент повторил запрос счетов, но до остальных шагов дело не дошло.
	for _, m := range methods {
		if m != "GetAccounts" {
			t.Fatalf("после сетевой ошибки вызван %s; все вызовы: %v", m, methods)
		}
	}
	if len(methods) == 0 {
		t.Fatal("счета не запрашивались")
	}
}

func TestSyncContinuesAfterBrokerError(t *testing.T) {
	unauthorized := func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Body:       io.NopCloser(strings.NewReader(`{"code":16,"message":"Authentication token is missing or invalid","description":"40003"}`)),
			Header:     http.Header{},
		}, nil
	}
	methods, err := syncWith(t, &fakeTransport{respond: unauthorized})

	// ответ брокера — не сеть: шаги идут дальше, справочники тоже запрашиваются.
	// На пустой базе часть шагов проходит без запросов, но счета не получены — синхронизация
	// не удалась: ошибка с ответом брокера (по ней окно поймёт, что токен не принят).
	if err == nil || strings.Contains(err.Error(), "broker unreachable") {
		t.Fatalf("err = %v, want ошибку брокера, не сетевую", err)
	}
	var apiErr *tinvest.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Errorf("err = %v, want 401 внутри", err)
	}
	called := strings.Join(methods, " ")
	for _, want := range []string{"GetAccounts", "Currencies", "Indicatives"} {
		if !strings.Contains(called, want) {
			t.Errorf("не вызван %s; вызовы: %v", want, methods)
		}
	}
}

func TestSyncOperationsFull(t *testing.T) {
	// У брокера: на счёте «a» операция «gone» удалена, «keep» на месте, «new» появилась;
	// по счёту «b» запрос операций падает — его прежние операции должны остаться.
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		var req struct {
			AccountID string `json:"accountId"`
			From      string `json:"from"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.AccountID == "b" {
			return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader(`{"code":3,"message":"invalid request","description":"30001"}`))}, nil
		}
		if !strings.HasPrefix(req.From, "2020-01-01") {
			t.Errorf("счёт %s: операции с %s, want с открытия 2020-01-01", req.AccountID, req.From)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"hasNext":false,"items":[
			{"id":"keep","date":"2025-01-10T10:00:00Z","type":"OPERATION_TYPE_INPUT","payment":{"currency":"rub","units":"1000"}},
			{"id":"new","date":"2026-11-01T10:00:00Z","type":"OPERATION_TYPE_INPUT","payment":{"currency":"rub","units":"5"}}]}`))}, nil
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
	opened := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	var accounts []store.Account
	for _, id := range []string{"a", "b"} {
		raw, _ := json.Marshal(tinvest.Account{ID: id, Type: "ACCOUNT_TYPE_TINKOFF", Status: string(tinvest.AccountStatusOpen), OpenedDate: opened})
		accounts = append(accounts, store.Account{ID: id, Raw: raw})
	}
	if err := st.SaveAccounts(ctx, accounts); err != nil {
		t.Fatal(err)
	}
	old := func(account, id string) store.Operation {
		return store.Operation{AccountID: account, ID: id, Date: time.Date(2025, time.January, 10, 10, 0, 0, 0, time.UTC), Raw: []byte(`{"id":"` + id + `"}`)}
	}
	if err := st.SaveOperations(ctx, []store.Operation{old("a", "gone"), old("a", "keep"), old("b", "b1"), old("b", "b2")}); err != nil {
		t.Fatal(err)
	}

	l := New(st, "RUB", logger)
	l.UseToken("token")
	err = l.syncOperations(ctx, true)
	if err == nil || !strings.Contains(err.Error(), "account b") {
		t.Fatalf("err = %v, want ошибку счёта b", err)
	}
	ids := func(account string) string {
		t.Helper()
		ops, err := st.Operations(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		var result []string
		for _, op := range ops {
			result = append(result, op.ID)
		}
		return strings.Join(result, " ")
	}
	// «a» заменён целиком: удалённой у брокера «gone» больше нет.
	if got := ids("a"); got != "keep new" {
		t.Errorf("счёт a: %q, want keep new", got)
	}
	// «b» не загрузился — прежние операции на месте.
	if got := ids("b"); got != "b1 b2" {
		t.Errorf("счёт b: %q, want b1 b2", got)
	}
}
