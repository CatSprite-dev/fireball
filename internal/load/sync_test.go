package load

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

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

func TestInitialSyncAndReadUSDPriceAtHistoryStart(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const shareUID = "489af134-061d-4424-b51c-d942429fc7fb"
	const usdUID = "a22a1263-8e1b-4546-a1aa-416463f104d3"
	previousDay := time.Date(2019, time.December, 30, 0, 0, 0, 0, time.UTC)
	windowStart := time.Date(2019, time.December, 31, 0, 0, 0, 0, time.UTC)
	nextRateDay := time.Date(2020, time.January, 3, 0, 0, 0, 0, time.UTC)
	buyDay := time.Date(2020, time.February, 14, 0, 0, 0, 0, time.UTC)

	history := map[string][]tinvest.Candle{
		shareUID: {
			{Time: windowStart, Close: tinvest.Quotation{Units: "32", Nano: 10_000_000}},
			{Time: buyDay, Close: tinvest.Quotation{Units: "33"}},
		},
		usdUID: {
			{Time: previousDay, Close: tinvest.Quotation{Units: "61", Nano: 985_000_000}},
			{Time: nextRateDay, Close: tinvest.Quotation{Units: "62", Nano: 100_000_000}},
			{Time: buyDay, Close: tinvest.Quotation{Units: "63"}},
		},
	}
	var mu sync.Mutex
	firstFrom := make(map[string]time.Time)
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		var body string
		switch method := path.Base(r.URL.Path); method {
		case "GetAccounts":
			body = `{"accounts":[{"id":"acc","type":"ACCOUNT_TYPE_TINKOFF","status":"ACCOUNT_STATUS_OPEN","openedDate":"2020-02-14T00:00:00Z"}]}`
		case "GetOperationsByCursor":
			body = fmt.Sprintf(`{"items":[{"id":"buy","date":"2020-02-14T10:00:00Z","state":"OPERATION_STATE_EXECUTED","type":"OPERATION_TYPE_BUY","instrumentUid":%q,"assetUid":"share","instrumentKind":"INSTRUMENT_TYPE_SHARE","instrumentType":"share","quantityDone":"1","payment":{"currency":"usd","units":"-32"}}]}`, shareUID)
		case "GetPortfolio":
			body = `{"accountId":"acc","positions":[]}`
		case "Currencies":
			body = fmt.Sprintf(`{"instruments":[{"uid":%q,"ticker":"USD000UTSTOM","classCode":"CETS","isoCurrencyName":"usd","nominal":{"currency":"usd","units":"1"}}]}`, usdUID)
		case "GetInstrumentBy":
			body = fmt.Sprintf(`{"instrument":{"uid":%q,"assetUid":"share","currency":"usd","instrumentType":"share"}}`, shareUID)
		case "Indicatives", "Shares", "Bonds", "Etfs":
			body = `{"instruments":[]}`
		case "GetCandles":
			var req struct {
				InstrumentID string                 `json:"instrumentId"`
				From         time.Time              `json:"from"`
				To           time.Time              `json:"to"`
				Interval     tinvest.CandleInterval `json:"interval"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				return nil, err
			}
			candles, ok := history[req.InstrumentID]
			if !ok || req.Interval != tinvest.CandleIntervalDay || req.From.IsZero() || !req.From.Before(req.To) {
				return nil, fmt.Errorf("неожиданный запрос свечей: %+v", req)
			}
			mu.Lock()
			if from, ok := firstFrom[req.InstrumentID]; !ok || req.From.Before(from) {
				firstFrom[req.InstrumentID] = req.From
			}
			mu.Unlock()

			response := tinvest.Candles{Candles: []tinvest.Candle{}}
			for _, c := range candles {
				if !c.Time.Before(req.From) && !c.Time.After(req.To) {
					response.Candles = append(response.Candles, c)
				}
			}
			raw, err := json.Marshal(response)
			if err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		default:
			return nil, fmt.Errorf("неожиданный метод API: %s", method)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(body))}, nil
	}}
	l := New(st, "RUB", logger)
	useTransport(l, transport)
	report, err := l.Sync(ctx, nil)
	if err != nil || len(report.Failed) != 0 {
		t.Fatalf("Sync: err = %v, ошибки шагов = %v", err, report.Failed)
	}

	for _, inst := range []struct {
		name, uid string
		firstDay  time.Time
	}{
		{"бумага", shareUID, windowStart},
		{"USD/RUB", usdUID, nextRateDay},
	} {
		from, ok := firstFrom[inst.uid]
		if !ok {
			t.Fatalf("%s: свечи не запрашивались", inst.name)
		}
		rows, err := st.Candles(ctx, inst.uid, previousDay.Format(time.DateOnly), buyDay.Format(time.DateOnly))
		if err != nil {
			t.Fatal(err)
		}
		var days []string
		for _, row := range rows {
			days = append(days, row.Day)
		}
		t.Logf("%s: самый ранний from=%s, дни в SQLite=%v", inst.name, from.Format(time.RFC3339), days)
		if inst.uid == usdUID {
			t.Logf("USD/RUB за 2019-12-30 сохранена: %t", slices.Contains(days, previousDay.Format(time.DateOnly)))
		}
		for _, day := range []time.Time{inst.firstDay, buyDay} {
			if !slices.Contains(days, day.Format(time.DateOnly)) {
				t.Errorf("%s: нет свечи за %s", inst.name, day.Format(time.DateOnly))
			}
		}
	}

	d, err := l.Read(ctx)
	if err != nil {
		t.Fatalf("Read после успешного Sync: %v", err)
	}
	price, ok := d.Market.Prices["share"].At(buyDay)
	if !ok || !price.Date.Equal(buyDay) || !price.Value.Equal(decimal.NewFromInt(2079)) {
		t.Errorf("цена в день покупки: got %+v (ok=%v), want 2079 RUB на %s", price, ok, buyDay.Format(time.DateOnly))
	}
}
