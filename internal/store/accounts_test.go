package store

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
)

func TestAccounts(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	got, err := s.Accounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("пустая база: got %d accounts, want 0", len(got))
	}

	first := Account{ID: "2000", Raw: []byte(`{"id":"2000","name":"ИИС"}`)}
	second := Account{ID: "1000", Raw: []byte(`{"id":"1000","name":"Брокерский"}`)}
	if err := s.SaveAccounts(ctx, []Account{first, second}); err != nil {
		t.Fatal(err)
	}
	check(t, s, []Account{second, first})

	renamed := Account{ID: "2000", Raw: []byte(`{"id":"2000","name":"ИИС закрыт"}`)}
	if err := s.SaveAccounts(ctx, []Account{renamed}); err != nil {
		t.Fatal(err)
	}
	check(t, s, []Account{second, renamed})
}

func check(t *testing.T, s *Store, want []Account) {
	t.Helper()
	got, err := s.Accounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d accounts, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ID != want[i].ID || !bytes.Equal(got[i].Raw, want[i].Raw) {
			t.Errorf("account %d: got %s %s, want %s %s", i, got[i].ID, got[i].Raw, want[i].ID, want[i].Raw)
		}
	}
}
