package ui

import (
	"context"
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
// calls — по порядку: sync, resync, targets <счёт>, read.
type gateSource struct {
	mu             sync.Mutex
	gate           chan struct{}
	err            error
	resyncErr      error
	targetsErr     error
	targetAccounts []string
	needSync       bool
	syncs          int
	calls          []string
	synced         time.Time
}

func (f *gateSource) Sync(context.Context) (load.SyncReport, error) {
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

func (f *gateSource) Resync(context.Context) error {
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
func (f *gateSource) Connect(context.Context, string) error { return nil }
func (f *gateSource) Connected() bool                       { return true }
func (f *gateSource) SaveTargets(context.Context, string, []load.Target) (bool, error) {
	return f.needSync, nil
}

func (f *gateSource) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.syncs
}

func newGateService(src *gateSource) (*PortfolioService, chan struct{}) {
	s := NewPortfolioService(src, func(string) error { return nil }, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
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
	// окно узнало о начале и о конце.
	if len(changed) != 2 {
		t.Errorf("событий состояния %d, want 2", len(changed))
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
	if err := s.SetToken(context.Background(), "new-token"); err != nil {
		t.Fatal(err)
	}
	close(src.gate)
	deadline := time.Now().Add(time.Second)
	for src.count() < 2 || s.SyncStatus().Running {
		if time.Now().After(deadline) {
			t.Fatalf("синхронизаций %d, want 2", src.count())
		}
		time.Sleep(time.Millisecond)
	}
}
