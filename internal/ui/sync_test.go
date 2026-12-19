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
	"sync"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// gateSource — источник, у которого Sync ждёт, пока не закроют gate, и возвращает err; Resync
// возвращает resyncErr, SyncTargets — targetsErr, SaveTargets — needSync; счета с целями в базе — targetAccounts.
// Sync и Resync перед работой проходят шаги steps.
// calls — по порядку: sync, resync, targets <счёт>, read.
type gateSource struct {
	mu             sync.Mutex
	gate           chan struct{}
	err            error
	resyncErr      error
	targetsErr     error
	targetAccounts []string
	needSync       bool
	steps          []string
	syncs          int
	calls          []string
	synced         time.Time
}

func (f *gateSource) Sync(_ context.Context, step func(string)) (load.SyncReport, error) {
	for _, name := range f.steps {
		step(name)
	}
	f.mu.Lock()
	f.syncs++
	f.calls = append(f.calls, "sync")
	gate, err := f.gate, f.err
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return load.SyncReport{}, err
}

func (f *gateSource) TargetAccounts(context.Context) ([]string, error) { return f.targetAccounts, nil }

func (f *gateSource) Resync(_ context.Context, step func(string)) error {
	for _, name := range f.steps {
		step(name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "resync")
	return f.resyncErr
}

func (f *gateSource) SyncTargets(_ context.Context, accountID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "targets "+accountID)
	return f.targetsErr
}

func (f *gateSource) Read(context.Context) (*load.Data, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "read")
	return &load.Data{Portfolio: &load.Portfolio{}, SyncedAt: f.synced}, nil
}

func (f *gateSource) log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, " ")
}
func (f *gateSource) Connect(context.Context, string, string, func() (func() error, error)) (string, error) {
	return "", nil
}
func (f *gateSource) Connected() bool { return true }
func (f *gateSource) SaveTargets(context.Context, string, []load.Target) (bool, error) {
	return f.needSync, nil
}

func (f *gateSource) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.syncs
}

func newGateService(src *gateSource) (*PortfolioService, chan struct{}) {
	s := NewPortfolioService(src, nil, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
	changed := make(chan struct{}, 100)
	s.statusChanged = func() { changed <- struct{}{} }
	return s, changed
}

// waitIdle ждёт, пока обновление закончится.
func waitIdle(t *testing.T, s *PortfolioService) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for s.SyncStatus().Running {
		if time.Now().After(deadline) {
			t.Fatal("обновление не закончилось")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRefreshOnlyOneAtATime(t *testing.T) {
	src := &gateSource{gate: make(chan struct{})}
	s, changed := newGateService(src)

	if !s.Refresh() {
		t.Fatal("первое обновление не запустилось")
	}
	if !s.SyncStatus().Running {
		t.Error("пока идёт обновление, Running = false")
	}
	// второе — и обычное, и полное — пока первое идёт, не запускается.
	if s.Refresh() || s.ResyncAll() {
		t.Error("второе обновление запустилось, пока идёт первое")
	}
	close(src.gate)
	waitIdle(t, s)
	if src.count() != 1 {
		t.Errorf("синхронизаций %d, want 1", src.count())
	}
	// окно узнало о начале, о шаге read (сборка данных) и о конце.
	if len(changed) != 3 {
		t.Errorf("событий состояния %d, want 3", len(changed))
	}

	// после конца — снова можно.
	src.gate = nil
	if !s.ResyncAll() {
		t.Fatal("полная перекачка не запустилась")
	}
	waitIdle(t, s)
}

// Полная перекачка: Resync, при успехе — докачка для счетов с целями из базы (её ошибка перекачку
// не отменяет) и новые данные. Не удалась — докачки для целей нет, данные из базы, итог — ошибка перекачки.
func TestResyncAll(t *testing.T) {
	for _, c := range []struct {
		name       string
		resyncErr  error
		targetsErr error
		calls      string
		result     string
		text       string
	}{
		{"успех", nil, nil, "resync targets acc1 targets acc2 read", SyncOK, ""},
		{"цели не докачались", nil, errors.New("candles: timeout"), "resync targets acc1 targets acc2 read", SyncOK, ""},
		{"сбой", errors.New("sync exchange: internal error"), nil, "resync read", SyncError, "sync exchange: internal error"},
	} {
		// данных в памяти нет: счета с целями берутся из базы.
		src := &gateSource{targetAccounts: []string{"acc1", "acc2"}, resyncErr: c.resyncErr, targetsErr: c.targetsErr}
		s, _ := newGateService(src)
		if !s.ResyncAll() {
			t.Fatalf("%s: перекачка не запустилась", c.name)
		}
		waitIdle(t, s)
		if got := src.log(); got != c.calls {
			t.Errorf("%s: вызовы %q, want %q", c.name, got, c.calls)
		}
		if got := s.SyncStatus(); got.Result != c.result || got.Error != c.text {
			t.Errorf("%s: %+v, want %s %q", c.name, got, c.result, c.text)
		}
	}
}

func TestSyncStatusResult(t *testing.T) {
	unauthorized := &tinvest.APIError{StatusCode: http.StatusUnauthorized, Code: "40003", Message: "Authentication token is missing or invalid"}
	forbidden := &tinvest.APIError{StatusCode: http.StatusForbidden, Code: "40002", Message: "Insufficient privileges"}
	offline := fmt.Errorf("sync stopped after accounts, broker unreachable: %w", &url.Error{Op: "Post", URL: "https://broker", Err: errors.New("network is unreachable")})
	certificate := fmt.Errorf("sync stopped after accounts, broker unreachable: %w", &url.Error{Op: "Post", URL: "https://broker", Err: &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}})
	synced := time.Date(2026, time.November, 30, 9, 15, 0, 0, time.UTC)

	checks := []struct {
		name   string
		err    error
		result string
		text   string
	}{
		{"всё прошло", nil, SyncOK, ""},
		// как отдаёт load.Sync: ошибки шагов вместе, 401 — внутри.
		{"401", errors.Join(fmt.Errorf("sync accounts: get accounts: %w", unauthorized), errors.New("sync portfolios: no accounts")), SyncUnauthorized, ""},
		{"403", fmt.Errorf("sync accounts: %w", forbidden), SyncUnauthorized, ""},
		{"нет сети", offline, SyncOffline, ""},
		{"сертификат", certificate, SyncCertificate, ""},
		{"другое", errors.Join(errors.New("sync accounts: database is locked"), errors.New("sync candles: timeout")), SyncError, "sync accounts: database is locked"},
	}
	for _, c := range checks {
		src := &gateSource{err: c.err, synced: synced}
		s, _ := newGateService(src)
		s.refresh(context.Background())
		got := s.SyncStatus()
		// данные из базы показываются при любом итоге; время — последней удачной синхронизации.
		if got.Running || got.Result != c.result || got.Error != c.text || got.SyncedAt != "2026-11-30T09:15:00Z" || !s.Ready() {
			t.Errorf("%s: %+v, Ready %v; want %s %q", c.name, got, s.Ready(), c.result, c.text)
		}
	}

	// до первой синхронизации в этом запуске итога нет.
	s, _ := newGateService(&gateSource{})
	if got := s.SyncStatus(); got.Result != "" || got.SyncedAt != "" {
		t.Errorf("до синхронизации: %+v", got)
	}
}

// Брокер ответил успешно, но собрать новый снимок не удалось. Без снимка итог
// обновления определяет, останется ли на экране первой загрузки кнопка «Повторить».
func TestSyncStatusReadFailure(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	readErr := errors.New("prices share: fx: no rate for date: USD on 2019-12-31")
	for _, c := range []struct {
		name     string
		previous bool
		resync   bool
	}{
		{"first_load", false, false},
		{"previous_snapshot", true, false},
		{"resync", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := &fakeSource{connected: true, readErr: readErr}
			s := NewPortfolioService(src, nil, "RUB", logger)
			var previous *load.Data
			var wantSyncedAt string
			if c.previous {
				previous = &load.Data{Portfolio: &load.Portfolio{}, SyncedAt: time.Date(2026, 11, 30, 9, 15, 0, 0, time.UTC)}
				wantSyncedAt = previous.SyncedAt.Format(time.RFC3339)
				s.data.Store(previous)
			}
			updated, failed := 0, 0
			s.notify = func() { updated++ }
			s.readFailed = func() { failed++ }
			wantFailed := 1
			switch {
			case c.resync:
				if !s.ResyncAll() {
					t.Fatal("полная перезагрузка не запустилась")
				}
				waitIdle(t, s)
			case c.previous:
				s.refresh(ctx)
			default:
				s.start(ctx)
				wantFailed = 2 // предварительное чтение при запуске и сборка после Sync
			}
			st := s.SyncStatus()
			if st.Running || st.Step != "" || st.Result != SyncError || st.Error == "" || len(st.Unsupported) != 0 {
				t.Errorf("после ошибки Read: %+v, want завершённое обновление с result=error и текстом ошибки", st)
			}
			if s.Ready() != c.previous || s.data.Load() != previous || st.SyncedAt != wantSyncedAt {
				t.Errorf("изменился снимок: Ready=%v, SyncedAt=%q, want %v и %q", s.Ready(), st.SyncedAt, c.previous, wantSyncedAt)
			}
			if updated != 0 || failed != wantFailed {
				t.Errorf("data:updated=%d, data:failed=%d, want 0 и %d", updated, failed, wantFailed)
			}
		})
	}

	t.Run("retry", func(t *testing.T) {
		src := &fakeSource{connected: true, readErr: readErr, accounts: []string{"acc"}}
		s := NewPortfolioService(src, nil, "RUB", logger)
		updated := 0
		s.notify = func() { updated++ }
		s.refresh(ctx)
		if s.Ready() || updated != 0 {
			t.Fatal("первая попытка опубликовала данные при ошибке Read")
		}
		src.readErr = nil
		if !s.Refresh() {
			t.Fatal("повторное обновление не запустилось")
		}
		waitIdle(t, s)
		st := s.SyncStatus()
		if st.Result != SyncOK || st.Error != "" || !s.Ready() || updated != 1 || src.syncs != 2 || src.reads != 2 {
			t.Errorf("после повтора: %+v, Ready=%v, data:updated=%d, Sync=%d, Read=%d", st, s.Ready(), updated, src.syncs, src.reads)
		}
	})

	// Ошибка чтения пустой базы не должна скрывать причину сбоя Sync.
	for _, c := range []struct {
		name   string
		err    error
		result string
		text   string
	}{
		{"unauthorized", &tinvest.APIError{StatusCode: http.StatusUnauthorized}, SyncUnauthorized, ""},
		{"offline", &url.Error{Err: errors.New("network is unreachable")}, SyncOffline, ""},
		{"certificate", &url.Error{Err: &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}}, SyncCertificate, ""},
		{"sync_error", errors.New("sync accounts: database is locked"), SyncError, "sync accounts: database is locked"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := &fakeSource{syncErr: c.err, readErr: errors.New("no supported accounts")}
			s := NewPortfolioService(src, nil, "RUB", logger)
			s.refresh(ctx)
			if st := s.SyncStatus(); src.reads != 1 || st.Result != c.result || st.Error != c.text {
				t.Errorf("Read=%d, статус %+v, want 1 и %s %q", src.reads, st, c.result, c.text)
			}
		})
	}

	// При успешной перезагрузке окно должно перейти с ResyncScreen к списку операций.
	t.Run("unsupported", func(t *testing.T) {
		src := &fakeSource{connected: true, readErr: &load.UnsupportedError{Operations: []load.UnsupportedOperation{
			{Type: "OPERATION_TYPE_INPUT_SECURITIES", Reason: load.ReasonUnknownType},
		}}}
		s := NewPortfolioService(src, nil, "RUB", logger)
		if !s.ResyncAll() {
			t.Fatal("полная перезагрузка не запустилась")
		}
		waitIdle(t, s)
		if st := s.SyncStatus(); st.Result != SyncOK || st.Error != "" || len(st.Unsupported) != 1 || s.Ready() {
			t.Errorf("после перезагрузки: %+v, Ready=%v, want ok со списком неподдерживаемых операций без данных", st, s.Ready())
		}
	})
}

// Новый токен, пока идёт обновление со старым: после него сразу ещё одно — уже с новым.
func TestSetTokenDuringRefresh(t *testing.T) {
	src := &gateSource{gate: make(chan struct{})}
	s, _ := newGateService(src)
	if !s.Refresh() {
		t.Fatal("обновление не запустилось")
	}
	for src.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.SetToken(context.Background(), "new-token", "")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("смена токена до окончания предыдущей синхронизации: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(src.gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for src.count() < 2 || s.SyncStatus().Running {
		if time.Now().After(deadline) {
			t.Fatalf("синхронизаций %d, want 2", src.count())
		}
		time.Sleep(time.Millisecond)
	}
}

// Step в SyncStatus идёт по шагам источника (повтор того же шага окну не сообщается), перед сборкой — read,
// после полной перекачки — targets; после окончания пустой.
func TestSyncStatusStep(t *testing.T) {
	for _, c := range []struct {
		name   string
		resync bool
		want   string
	}{
		{"обычное", false, "/true accounts/true candles/true read/true /false"},
		{"полная перекачка", true, "/true accounts/true candles/true targets/true read/true /false"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := &gateSource{steps: []string{load.StepAccounts, load.StepAccounts, load.StepCandles}}
			s, _ := newGateService(src)
			var mu sync.Mutex
			var seen []string
			s.statusChanged = func() {
				st := s.SyncStatus()
				mu.Lock()
				seen = append(seen, fmt.Sprintf("%s/%v", st.Step, st.Running))
				mu.Unlock()
			}
			start := s.Refresh
			if c.resync {
				start = s.ResyncAll
			}
			if !start() {
				t.Fatal("обновление не запустилось")
			}
			waitIdle(t, s)
			mu.Lock()
			got := strings.Join(seen, " ")
			mu.Unlock()
			if got != c.want {
				t.Errorf("шаги %s, want %s", got, c.want)
			}
			if st := s.SyncStatus(); st.Step != "" || st.Running {
				t.Errorf("после окончания %+v", st)
			}
		})
	}
}

func TestRemovalExcludesWrites(t *testing.T) {
	src := &gateSource{gate: make(chan struct{})}
	s, _ := newGateService(src)
	if !s.Refresh() {
		t.Fatal("обновление не началось")
	}
	if _, ok := BeginExclusiveUserDataOperation(s); ok {
		t.Fatal("удаление во время синхронизации")
	}
	close(src.gate)
	waitIdle(t, s)
	release, ok := BeginExclusiveUserDataOperation(s)
	if !ok {
		t.Fatal("удаление после синхронизации не разрешено")
	}
	if s.Refresh() || s.ResyncAll() {
		t.Error("обновление во время удаления")
	}
	if _, err := s.SetToken(context.Background(), "test", ""); err == nil {
		t.Error("смена токена во время удаления")
	}
	if err := s.SetTargets(context.Background(), "a", nil); err == nil {
		t.Error("сохранение целей во время удаления")
	}
	release()
	if !s.Refresh() {
		t.Error("обновление после отмены удаления не началось")
	}
	waitIdle(t, s)
}

func TestAccountsChangedHidesSnapshot(t *testing.T) {
	src := &gateSource{err: load.ErrAccountsChanged}
	s, _ := newGateService(src)
	s.data.Store(&load.Data{Portfolio: &load.Portfolio{}})
	s.refresh(context.Background())
	if s.Ready() || s.SyncStatus().Result != SyncAccountsChanged || src.log() != "sync" || s.Refresh() || s.ResyncAll() {
		t.Fatal("при смене счетов остались доступны старый снимок или синхронизация")
	}
}
