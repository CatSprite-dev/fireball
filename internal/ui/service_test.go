package ui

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
	"strings"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// fakeSource — источник без сети: Read отдаёт данные со счетами из accounts;
// Connect подключает, если connectErr пустой; SaveTargets возвращает needSync.
type fakeSource struct {
	syncErr    error
	readErr    error
	connectErr error
	connected  bool
	needSync   bool
	accounts   []string
	syncs      int
	reads      int
}

func (f *fakeSource) Connect(_ context.Context, _, _ string, save func() (func() error, error)) (string, error) {
	if f.connectErr != nil {
		return "", f.connectErr
	}
	if _, err := save(); err != nil {
		return "", err
	}
	f.connected = true
	return "", nil
}

func (f *fakeSource) Connected() bool { return f.connected }

func (f *fakeSource) SaveTargets(context.Context, string, []load.Target) (bool, error) {
	return f.needSync, nil
}

func (f *fakeSource) SyncTargets(context.Context, string) error { return nil }

func (f *fakeSource) Resync(context.Context, func(string)) error { return nil }

func (f *fakeSource) Sync(context.Context, func(string)) (load.SyncReport, error) {
	f.syncs++
	return load.SyncReport{}, f.syncErr
}

func (f *fakeSource) TargetAccounts(context.Context) ([]string, error) { return nil, nil }

func (f *fakeSource) Read(context.Context) (*load.Data, error) {
	f.reads++
	if f.readErr != nil {
		return nil, f.readErr
	}
	p := &load.Portfolio{}
	for _, id := range f.accounts {
		p.Accounts = append(p.Accounts, load.Account{Account: tinvest.Account{ID: id, Name: id}})
	}
	return &load.Data{Portfolio: p, Today: time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)}, nil
}

func TestServiceRefresh(t *testing.T) {
	ctx := context.Background()
	src := &fakeSource{accounts: []string{"a"}}
	s := NewPortfolioService(src, nil, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
	updates := 0
	s.notify = func() { updates++ }

	ids := func() []string {
		t.Helper()
		accounts, err := s.Accounts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var result []string
		for _, a := range accounts {
			result = append(result, a.ID)
		}
		return result
	}

	if s.Ready() {
		t.Fatal("до refresh: Ready = true")
	}
	if _, err := s.Accounts(ctx); !errors.Is(err, ErrNotReady) {
		t.Fatalf("до refresh: err = %v, want ErrNotReady", err)
	}

	s.refresh(ctx)
	if !s.Ready() {
		t.Fatal("после refresh: Ready = false")
	}
	if got := ids(); len(got) != 1 || got[0] != "a" || updates != 1 {
		t.Fatalf("после refresh: счета %v, событий %d", got, updates)
	}

	// брокер недоступен: снимок всё равно собирается из базы.
	src.syncErr, src.accounts = errors.New("network down"), []string{"a", "b"}
	s.refresh(ctx)
	if got := ids(); len(got) != 2 || updates != 2 || src.syncs != 2 {
		t.Fatalf("Sync с ошибкой: счета %v, событий %d, синхронизаций %d", got, updates, src.syncs)
	}

	// снимок не собрался: остаётся старый, окну не о чем сообщать.
	src.readErr, src.accounts = errors.New("db locked"), []string{"c"}
	s.refresh(ctx)
	if got := ids(); len(got) != 2 || got[1] != "b" || updates != 2 {
		t.Fatalf("Read с ошибкой: счета %v, событий %d", got, updates)
	}
}

func TestSetToken(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	unauthorized := &tinvest.APIError{StatusCode: http.StatusUnauthorized, Code: "40003", Message: "Authentication token is missing or invalid"}
	offline := fmt.Errorf("get accounts: %w", &url.Error{Op: "Post", URL: "https://broker", Err: errors.New("network is unreachable")})
	certificate := fmt.Errorf("get accounts: %w", &url.Error{Op: "Post", URL: "https://broker", Err: &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}})

	checks := []struct {
		name string
		err  error
		want string
	}{
		{"токен не подошёл", fmt.Errorf("check token: %w", unauthorized), "Токен не подошёл"},
		{"нет сети", offline, "Не удаётся соединиться с сервером Т-Инвестиций. Если включён VPN, попробуйте его выключить или добавить tbank.ru в исключения"},
		{"сертификат", certificate, "Не удалось проверить сертификат сервера Т-Инвестиций"},
	}
	for _, c := range checks {
		src := &fakeSource{connectErr: c.err, accounts: []string{"a"}}
		saved, updates := 0, 0
		s := NewPortfolioService(src, func(string) (func() error, error) { saved++; return nil, nil }, "RUB", logger)
		s.notify = func() { updates++ }

		_, err := s.SetToken(ctx, "secret-token", "")
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret-token") {
			t.Errorf("%s: токен в тексте ошибки", c.name)
		}
		// загрузка не запущена: ей нечего ждать, но дадим ей шанс проявиться.
		time.Sleep(20 * time.Millisecond)
		if saved != 0 || updates != 0 || src.syncs != 0 || s.Ready() {
			t.Errorf("%s: сохранений %d, событий %d, синхронизаций %d, Ready %v; want всё нулевое", c.name, saved, updates, src.syncs, s.Ready())
		}
	}

	t.Run("успех", func(t *testing.T) {
		src := &fakeSource{accounts: []string{"a"}}
		var saved string
		s := NewPortfolioService(src, func(token string) (func() error, error) { saved = token; return nil, nil }, "RUB", logger)
		done := make(chan struct{}, 1)
		s.notify = func() { done <- struct{}{} }

		// ctx вызова отменяется сразу после ответа, как у окна: загрузка должна идти на своём.
		callCtx, cancel := context.WithCancel(ctx)
		if _, err := s.SetToken(callCtx, "secret-token", ""); err != nil {
			t.Fatal(err)
		}
		cancel()
		if saved != "secret-token" || !s.Connected() {
			t.Fatalf("сохранён %q, Connected %v", saved, s.Connected())
		}
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("загрузка после SetToken не закончилась")
		}
		if !s.Ready() {
			t.Error("после загрузки Ready = false")
		}
	})
}

// В базе операции, которые не посчитать: данных у окна нет, даже прежних, а в SyncStatus их список
// по типам. Следующий удачный Read список снимает и возвращает данные.
func TestServiceUnsupported(t *testing.T) {
	ctx := context.Background()
	src := &fakeSource{accounts: []string{"a"}}
	s := NewPortfolioService(src, nil, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))

	s.refresh(ctx)
	if !s.Ready() {
		t.Fatal("после refresh: Ready = false")
	}

	day := time.Date(2025, time.March, 3, 0, 0, 0, 0, time.UTC)
	src.readErr = &load.UnsupportedError{Operations: []load.UnsupportedOperation{
		{Account: "Брокерский", Type: "OPERATION_TYPE_INPUT_SECURITIES", Name: "Зачисление ценных бумаг", Date: day, Reason: load.ReasonUnknownType},
		{Account: "ИИС", Type: "OPERATION_TYPE_DIVIDEND_TRANSFER", Date: day, Reason: load.ReasonNoInstrument},
		{Account: "ИИС", Type: "OPERATION_TYPE_INPUT_SECURITIES", Date: day, Reason: load.ReasonUnknownType},
	}}
	s.refresh(ctx)
	if s.Ready() {
		t.Error("операции не посчитать: Ready = true, want прежних данных нет")
	}
	if _, err := s.Accounts(ctx); !errors.Is(err, ErrNotReady) {
		t.Errorf("операции не посчитать: err = %v, want ErrNotReady", err)
	}
	got := s.SyncStatus().Unsupported
	want := []UnsupportedType{
		{Type: "OPERATION_TYPE_DIVIDEND_TRANSFER", Reason: load.ReasonNoInstrument, Count: 1, Accounts: []string{"ИИС"}},
		{Type: "OPERATION_TYPE_INPUT_SECURITIES", Name: "Зачисление ценных бумаг", Reason: load.ReasonUnknownType, Count: 2, Accounts: []string{"Брокерский", "ИИС"}},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("список:\n got %+v\nwant %+v", got, want)
	}

	src.readErr = nil
	s.refresh(ctx)
	if !s.Ready() || len(s.SyncStatus().Unsupported) != 0 {
		t.Errorf("после удачного Read: Ready %v, список %+v", s.Ready(), s.SyncStatus().Unsupported)
	}
}

func TestStartWithoutVerifiedToken(t *testing.T) {
	source := &fakeSource{accounts: []string{"old"}}
	s := NewPortfolioService(source, nil, "RUB", slog.Default())
	s.start(context.Background())
	if s.Ready() || source.reads != 0 || source.syncs != 0 {
		t.Fatal("прежняя история загружена до проверки токена")
	}
}
