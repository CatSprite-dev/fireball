package ui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// fakeSource — источник без сети: Read отдаёт снимок со счетами из accounts.
type fakeSource struct {
	syncErr  error
	readErr  error
	accounts []string
	syncs    int
}

func (f *fakeSource) Sync(context.Context) error {
	f.syncs++
	return f.syncErr
}

func (f *fakeSource) Read(context.Context) (*load.Data, error) {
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
	s := NewPortfolioService(src, "RUB", slog.New(slog.NewTextHandler(io.Discard, nil)))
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
