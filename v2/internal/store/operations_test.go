package store

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOperations(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 12, 0, 0, 0, time.UTC) }

	got, err := s.Operations(ctx, "acc")
	if err != nil || len(got) != 0 {
		t.Fatalf("пустая база: %v, %v", got, err)
	}
	if _, ok, err := s.LastOperationDate(ctx, "acc"); ok || err != nil {
		t.Fatalf("пустая база: last ok=%v, err=%v", ok, err)
	}

	ops := []Operation{
		{AccountID: "acc", ID: "b", Date: day(3), Raw: []byte(`{"id":"b"}`)},
		{AccountID: "acc", ID: "a", Date: day(5), Raw: []byte(`{"id":"a"}`)},
		{AccountID: "acc", ID: "c", Date: day(3), Raw: []byte(`{"id":"c"}`)},
		{AccountID: "other", ID: "a", Date: day(1), Raw: []byte(`{"id":"a","other":true}`)},
	}
	if err := s.SaveOperations(ctx, ops); err != nil {
		t.Fatal(err)
	}
	checkOperations(t, s, "acc", []Operation{ops[0], ops[2], ops[1]})

	moved := Operation{AccountID: "acc", ID: "a", Date: day(1), Raw: []byte(`{"id":"a","state":"done"}`)}
	if err := s.SaveOperations(ctx, []Operation{moved}); err != nil {
		t.Fatal(err)
	}
	checkOperations(t, s, "acc", []Operation{moved, ops[0], ops[2]})
	checkOperations(t, s, "other", []Operation{ops[3]})

	last, ok, err := s.LastOperationDate(ctx, "acc")
	if err != nil || !ok || !last.Equal(day(3)) {
		t.Errorf("last = %s %v %v, want %s", last, ok, err, day(3))
	}
}

func checkOperations(t *testing.T, s *Store, accountID string, want []Operation) {
	t.Helper()
	got, err := s.Operations(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%s: got %d operations, want %d", accountID, len(got), len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.AccountID != w.AccountID || g.ID != w.ID || !g.Date.Equal(w.Date) || !bytes.Equal(g.Raw, w.Raw) {
			t.Errorf("%s #%d: got %s %s %s %s, want %s %s %s %s", accountID, i, g.AccountID, g.ID, g.Date, g.Raw, w.AccountID, w.ID, w.Date, w.Raw)
		}
	}
}
