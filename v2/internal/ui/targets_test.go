package ui

import (
	"context"
	"errors"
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

func (f *slowSource) Sync(context.Context, func(string)) (load.SyncReport, error) {
	<-f.syncGate
	return load.SyncReport{}, nil
}
func (f *slowSource) Resync(context.Context, func(string)) error       { return nil }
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

func (f *slowSource) SaveTargets(_ context.Context, _ string, targets []load.Target) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.targets = targets
	return false, nil
}

func (f *slowSource) SyncTargets(_ context.Context, accountID string) error {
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

	// большой refresh повис в Sync; цели сохраняются и показываются, не дожидаясь его, без докачки.
	refreshed := make(chan struct{})
	go func() { s.refresh(ctx); close(refreshed) }()
	if err := s.SetTargets(ctx, "acc", []TargetInput{{Key: "sber", UID: "sber-uid", Weight: "60"}}); err != nil {
		t.Fatal(err)
	}
	wait("после SetTargets")
	if weight() != "60" || len(src.synced) != 0 {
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

// SetTargets по needSync из SaveTargets: знакомые бумаги — только сборка из базы, без сети;
// незнакомая при подключённом брокере — обычное обновление; без брокера — только сборка.
func TestSetTargetsNeedSync(t *testing.T) {
	cases := []struct {
		name      string
		needSync  bool
		connected bool
		syncs     int
	}{
		{"знакомые", false, true, 0},
		{"незнакомая", true, true, 1},
		{"незнакомая без брокера", true, false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := &fakeSource{accounts: []string{"acc"}, needSync: c.needSync, connected: c.connected}
			s := NewPortfolioService(src, func(string) error { return nil }, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
			updates := make(chan struct{}, 10)
			s.notify = func() { updates <- struct{}{} }
			if err := s.SetTargets(context.Background(), "acc", []TargetInput{{Key: "sber", UID: "sber-uid", Weight: "100"}}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-updates:
			case <-time.After(time.Second):
				t.Fatal("данные не обновились")
			}
			waitIdle(t, s)
			if src.syncs != c.syncs || src.reads != 1 {
				t.Errorf("синхронизаций %d, сборок %d; want %d и 1", src.syncs, src.reads, c.syncs)
			}
		})
	}
}

// Сборка данных после SetTargets упала — и только сборка из базы, и через обновление, которое SetTargets
// запустил: окно получает data:failed, а не data:updated, иначе «Пересчитываю…» в Пропорциях висит.
func TestSetTargetsReadFailed(t *testing.T) {
	for _, needSync := range []bool{false, true} {
		t.Run(map[bool]string{false: "только сборка", true: "через обновление"}[needSync], func(t *testing.T) {
			src := &fakeSource{accounts: []string{"acc"}, needSync: needSync, connected: true, readErr: errors.New("database is locked")}
			s := NewPortfolioService(src, func(string) error { return nil }, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
			updated, failed := make(chan struct{}, 10), make(chan struct{}, 10)
			s.notify = func() { updated <- struct{}{} }
			s.readFailed = func() { failed <- struct{}{} }
			if err := s.SetTargets(context.Background(), "acc", []TargetInput{{Key: "sber", UID: "sber-uid", Weight: "100"}}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-failed:
			case <-updated:
				t.Fatal("data:updated при упавшей сборке")
			case <-time.After(time.Second):
				t.Fatal("окно не узнало, что сборка не удалась")
			}
			waitIdle(t, s)
			if len(updated) != 0 {
				t.Error("data:updated при упавшей сборке")
			}
		})
	}
}

// Незнакомая бумага, пока идёт обновление: после него сразу ещё одно, иначе её цена осталась бы старой.
func TestSetTargetsDuringRefresh(t *testing.T) {
	src := &gateSource{gate: make(chan struct{}), needSync: true}
	s, _ := newGateService(src)
	if !s.Refresh() {
		t.Fatal("обновление не запустилось")
	}
	for src.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	if err := s.SetTargets(context.Background(), "acc", []TargetInput{{Key: "sber", UID: "sber-uid", Weight: "100"}}); err != nil {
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
