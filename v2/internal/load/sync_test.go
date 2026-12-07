package load

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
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

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	l := New(st, "RUB", logger)
	useTransport(l, transport)
	_, err = l.Sync(ctx, nil)
	return transport.methods, err
}

func TestSyncWithoutToken(t *testing.T) {
	transport := &fakeTransport{respond: func(*http.Request) (*http.Response, error) {
		return nil, errors.New("сеть не должна вызываться")
	}}

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	l := New(st, "RUB", logger)
	l.transport = transport
	if l.Connected() {
		t.Fatal("без токена Connected = true")
	}
	if _, err := l.Sync(ctx, nil); !errors.Is(err, ErrNoToken) {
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

// Сертификат не проверен: запрос счетов один, без повторов, остальные шаги не идут.
func TestSyncStopsOnCertificateError(t *testing.T) {
	certErr := &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}
	methods, err := syncWith(t, &fakeTransport{respond: func(*http.Request) (*http.Response, error) { return nil, certErr }})

	if !IsCertificateError(err) || IsNetworkError(err) {
		t.Fatalf("err = %v, want ошибку сертификата", err)
	}
	if len(methods) != 1 || methods[0] != "GetAccounts" {
		t.Errorf("вызовы %v, want один GetAccounts", methods)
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

func TestBrokerErrors(t *testing.T) {
	tests := []struct {
		name                               string
		err                                error
		unauthorized, network, certificate bool
	}{
		{"401", fmt.Errorf("sync: %w", &tinvest.APIError{StatusCode: http.StatusUnauthorized}), true, false, false},
		{"403", &tinvest.APIError{StatusCode: http.StatusForbidden}, true, false, false},
		{"500", &tinvest.APIError{StatusCode: http.StatusInternalServerError}, false, false, false},
		{"нет сети", fmt.Errorf("get accounts: %w", &url.Error{Op: "Post", URL: "https://invest", Err: errors.New("no route")}), false, true, false},
		{"сертификат", fmt.Errorf("get accounts: %w", &url.Error{Op: "Post", URL: "https://invest", Err: &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}}), false, false, true},
		{"nil", nil, false, false, false},
	}
	for _, tt := range tests {
		if got := IsUnauthorized(tt.err); got != tt.unauthorized {
			t.Errorf("%s: IsUnauthorized = %v", tt.name, got)
		}
		if got := IsNetworkError(tt.err); got != tt.network {
			t.Errorf("%s: IsNetworkError = %v", tt.name, got)
		}
		if got := IsCertificateError(tt.err); got != tt.certificate {
			t.Errorf("%s: IsCertificateError = %v", tt.name, got)
		}
	}
}

// step вызывается перед каждым шагом Sync, по порядку; Resync проходит те же шаги во временной базе.
func TestSyncSteps(t *testing.T) {
	transport := &fakeTransport{respond: func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`)), Header: http.Header{}}, nil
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

	want := strings.Join([]string{StepAccounts, StepOperations, StepPortfolios, StepInstruments, StepExchange,
		StepBonds, StepLogos, StepCandles, StepAccrued}, " ")
	var steps []string
	record := func(name string) { steps = append(steps, name) }
	l.Sync(ctx, record)
	if got := strings.Join(steps, " "); got != want {
		t.Errorf("Sync: шаги %s, want %s", got, want)
	}
	steps = nil
	l.Resync(ctx, record)
	if got := strings.Join(steps, " "); got != want {
		t.Errorf("Resync: шаги %s, want %s", got, want)
	}
	// nil допустим: шаги идут без вызова.
	l.Sync(ctx, nil)
}
