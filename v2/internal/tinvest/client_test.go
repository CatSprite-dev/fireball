package tinvest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := New("test-token", logger)
	c.baseURL = server.URL + "/rest/test.v1"
	c.backoffBase = time.Millisecond
	return c
}

func TestRetryOn503(t *testing.T) {
	var calls atomic.Int32

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"accounts":[]}`))
	})

	_, err := c.GetAccounts(context.Background(), AccountStatusAll)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("server got %d calls, want 3", got)
	}
}

func TestNoRetryOn401(t *testing.T) {
	var calls atomic.Int32

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"code":16,"message":"Authentication token is missing or invalid","description":"40003"}`))
	})

	_, err := c.GetAccounts(context.Background(), AccountStatusAll)

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *APIError, got %v", err)
	}
	if apiErr.StatusCode != http.StatusUnauthorized || apiErr.Code != "40003" {
		t.Fatalf("got %+v", apiErr)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("server got %d calls, want 1", got)
	}
}

func TestRetryOn429UsesResetHeader(t *testing.T) {
	var calls atomic.Int32

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("X-Ratelimit-Reset", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte(`{"accounts":[]}`))
	})

	start := time.Now()
	if _, err := c.GetAccounts(context.Background(), AccountStatusAll); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := calls.Load(); got != 2 {
		t.Fatalf("server got %d calls, want 2", got)
	}
	if waited := time.Since(start); waited < time.Second {
		t.Fatalf("waited %v, want at least 1s from X-Ratelimit-Reset", waited)
	}
}

func TestAPIErrorNonJSONBody(t *testing.T) {
	var calls atomic.Int32

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte("<html><body>502 Bad Gateway</body></html>"))
	})

	_, err := c.GetAccounts(context.Background(), AccountStatusAll)

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *APIError, got %v", err)
	}
	if apiErr.StatusCode != http.StatusBadGateway || !strings.Contains(apiErr.Message, "Bad Gateway") {
		t.Fatalf("got %+v", apiErr)
	}
	if got := calls.Load(); got != maxAttempts {
		t.Fatalf("server got %d calls, want %d", got, maxAttempts)
	}
}

func TestRetryOnConnectionDrop(t *testing.T) {
	var calls atomic.Int32

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		w.Write([]byte(`{"accounts":[]}`))
	})

	if _, err := c.GetAccounts(context.Background(), AccountStatusAll); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("server got %d calls, want 2", got)
	}
}

// toServer отправляет любой запрос клиента (и к CDN логотипов) на тестовый сервер.
type toServer struct{ host string }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = "http", s.host
	return http.DefaultTransport.RoundTrip(r)
}

// Запросов API и логотипов через один клиент одновременно не больше 10 — и все 10 мест заняты.
func TestConcurrencyLimit(t *testing.T) {
	var current, peak atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := current.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		current.Add(-1)
		w.Write([]byte(`{"candles":[]}`))
	}))
	t.Cleanup(server.Close)

	c := New("test-token", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.baseURL = server.URL + "/rest/test.v1"
	c.httpClient = &http.Client{Transport: toServer{host: strings.TrimPrefix(server.URL, "http://")}}

	ctx := context.Background()
	errs := make(chan error, 40)
	for i := range 40 {
		go func() {
			var err error
			if i%2 == 0 {
				_, err = c.DoRequest(ctx, "MarketDataService/GetCandles", struct{}{})
			} else {
				_, err = c.GetLogo(ctx, "logo.png")
			}
			errs <- err
		}()
	}
	for range 40 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if got := peak.Load(); got != 10 {
		t.Errorf("одновременно запросов %d, want 10", got)
	}
}

// Никто не слушает порт: не соединились — только maxConnectAttempts попыток, а не maxAttempts.
func TestConnectErrorAttempts(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()

	c := New("test-token", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.baseURL = "http://" + addr + "/rest/test.v1"
	c.backoffBase = time.Millisecond
	tr := connectTransport.Clone()
	c.httpClient.Transport = tr
	var dials atomic.Int32
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(1)
		return dial(ctx, network, address)
	}

	if _, err := c.GetAccounts(context.Background(), AccountStatusAll); err == nil {
		t.Fatal("ошибки нет, want «не соединились»")
	}
	if got := dials.Load(); got != maxConnectAttempts {
		t.Errorf("попыток %d, want %d", got, maxConnectAttempts)
	}
}

// 503 — ответ брокера, а не обрыв соединения: по-прежнему maxAttempts попыток.
func TestServerErrorAttempts(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	if _, err := c.GetAccounts(context.Background(), AccountStatusAll); err == nil {
		t.Fatal("ошибки нет, want 503")
	}
	if got := calls.Load(); got != maxAttempts {
		t.Errorf("попыток %d, want %d", got, maxAttempts)
	}
}
