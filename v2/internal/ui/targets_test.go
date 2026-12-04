package ui

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// slowSource — источник, у которого большой Sync висит, пока не закроют syncGate, а Read номер
// slowRead ждёт readGate. Read отдаёт данные с целями, сохранёнными на момент начала Read.
type slowSource struct {
	mu       sync.Mutex
	targets  []load.Target
	reads    int
	slowRead int
	syncGate chan struct{}
	readGate chan struct{}
	synced   []string
}

func (f *slowSource) Sync(context.Context) (load.SyncReport, error) {
	<-f.syncGate
	return load.SyncReport{}, nil
}
func (f *slowSource) Resync(context.Context) error                     { return nil }
func (f *slowSource) TargetAccounts(context.Context) ([]string, error) { return nil, nil }

func (f *slowSource) Read(context.Context) (*load.Data, error) {
	f.mu.Lock()
	f.reads++
	n, targets := f.reads, append([]load.Target(nil), f.targets...)
	f.mu.Unlock()
	if n == f.slowRead {
		<-f.readGate
	}
	return &load.Data{
		Portfolio: &load.Portfolio{Accounts: []load.Account{{Account: tinvest.Account{ID: "acc"}}}},
		Targets:   map[string][]load.Target{"acc": targets},
	}, nil
}

func (f *slowSource) Connect(context.Context, string) error { return nil }
func (f *slowSource) Connected() bool                       { return true }

func (f *slowSource) SaveTargets(_ context.Context, _ string, targets []load.Target) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.targets = targets
	return nil, nil
}

func (f *slowSource) SyncTargets(_ context.Context, accountID string, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.synced = append(f.synced, accountID)
	return nil
}

func TestSetTargetsDoesNotWaitRefresh(t *testing.T) {
	ctx := context.Background()
	src := &slowSource{syncGate: make(chan struct{}), readGate: make(chan struct{})}
	s := NewPortfolioService(src, func(string) error { return nil }, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
	updates := make(chan struct{}, 10)
	s.notify = func() { updates <- struct{}{} }
	wait := func(what string) {
		t.Helper()
		select {
		case <-updates:
		case <-time.After(time.Second):
			t.Fatalf("%s: данные не обновились", what)
		}
	}
	weight := func() string {
		t.Helper()
		got, err := s.Targets(ctx, "acc")
		if err != nil || len(got) != 1 {
			t.Fatalf("цели %+v, %v", got, err)
		}
		return got[0].Weight
	}

	// большой refresh повис в Sync; цели сохраняются и показываются, не дожидаясь его.
	refreshed := make(chan struct{})
	go func() { s.refresh(ctx); close(refreshed) }()
	if err := s.SetTargets(ctx, "acc", []TargetInput{{Key: "sber", UID: "sber-uid", Weight: "60"}}); err != nil {
		t.Fatal(err)
	}
	wait("после SetTargets")
	if weight() != "60" || len(src.synced) != 1 || src.synced[0] != "acc" {
		t.Fatalf("доля %s, докачка для %v", weight(), src.synced)
	}

	// Read большого refresh начался раньше и задержался; Read после новых целей — позже, но быстрый.
	// Медленный старый снимок не затирает новые цели.
	src.mu.Lock()
	src.slowRead = src.reads + 1
	src.mu.Unlock()
	close(src.syncGate)
	for {
		src.mu.Lock()
		started := src.reads == src.slowRead
		src.mu.Unlock()
		if started {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := s.SetTargets(ctx, "acc", []TargetInput{{Key: "sber", UID: "sber-uid", Weight: "100"}}); err != nil {
		t.Fatal(err)
	}
	wait("после второго SetTargets")
	close(src.readGate)
	<-refreshed
	if got := weight(); got != "100" {
		t.Errorf("после медленного старого Read доля %s, want 100", got)
	}
}
