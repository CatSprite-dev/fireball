package load

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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

	err = New(tinvest.New("token", logger), st, "RUB", logger).Sync(ctx)
	return transport.methods, err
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
	// На пустой базе часть шагов проходит без запросов, поэтому общей ошибки может и не быть.
	if err != nil && strings.Contains(err.Error(), "broker unreachable") {
		t.Fatalf("ошибка брокера принята за сетевую: %v", err)
	}
	called := strings.Join(methods, " ")
	for _, want := range []string{"GetAccounts", "Currencies", "Indicatives"} {
		if !strings.Contains(called, want) {
			t.Errorf("не вызван %s; вызовы: %v", want, methods)
		}
	}
}
