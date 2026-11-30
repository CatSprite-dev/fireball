package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// gateSource — источник, у которого Sync ждёт, пока не закроют gate, и возвращает err.
type gateSource struct {
	mu     sync.Mutex
	gate   chan struct{}
	err    error
	syncs  int
	full   []bool
	synced time.Time
}

func (f *gateSource) Sync(_ context.Context, full bool) error {
	f.mu.Lock()
	f.syncs++
	f.full = append(f.full, full)
	gate, err := f.gate, f.err
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return err
}

func (f *gateSource) Read(context.Context) (*load.Data, error) {
	return &load.Data{Portfolio: &load.Portfolio{}, SyncedAt: f.synced}, nil
}
func (f *gateSource) Connect(context.Context, string) error                    { return nil }
func (f *gateSource) Connected() bool                                          { return true }
func (f *gateSource) SaveTargets(context.Context, string, []load.Target) error { return nil }
func (f *gateSource) SyncTargets(context.Context, string) error                { return nil }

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

	// после конца — снова можно; полная перекачка доходит до Sync с full.
	src.gate = nil
	if !s.ResyncAll() {
		t.Fatal("полная перекачка не запустилась")
	}
	waitIdle(t, s)
	if len(src.full) != 2 || src.full[0] || !src.full[1] {
		t.Errorf("full по синхронизациям: %v, want [false true]", src.full)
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
		s.refresh(context.Background(), false)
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
