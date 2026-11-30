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

func TestReplaceOperations(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 12, 0, 0, 0, time.UTC) }
	ids := func(account string) string {
		t.Helper()
		ops, err := s.Operations(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		var out []byte
		for _, op := range ops {
			out = append(out, op.ID...)
			out = append(out, '=')
			out = append(out, op.Raw...)
			out = append(out, ' ')
		}
		return string(out)
	}

	if err := s.SaveOperations(ctx, []Operation{
		{AccountID: "acc", ID: "a", Date: day(1), Raw: []byte(`1`)},
		{AccountID: "acc", ID: "b", Date: day(2), Raw: []byte(`1`)},
		{AccountID: "other", ID: "x", Date: day(1), Raw: []byte(`1`)},
	}); err != nil {
		t.Fatal(err)
	}
	// у брокера «b» больше нет, «a» изменилась, появилась «c»: счёт заменяется целиком, другой — не тронут.
	if err := s.ReplaceOperations(ctx, "acc", []Operation{
		{AccountID: "acc", ID: "a", Date: day(1), Raw: []byte(`2`)},
		{AccountID: "acc", ID: "c", Date: day(3), Raw: []byte(`2`)},
	}); err != nil {
		t.Fatal(err)
	}
	if got := ids("acc"); got != "a=2 c=2 " {
		t.Errorf("acc: %q", got)
	}
	if got := ids("other"); got != "x=1 " {
		t.Errorf("other: %q", got)
	}

	// ошибка посередине (чужая операция в списке) — прежние операции счёта на месте.
	err := s.ReplaceOperations(ctx, "acc", []Operation{
		{AccountID: "acc", ID: "d", Date: day(4), Raw: []byte(`3`)},
		{AccountID: "other", ID: "y", Date: day(4), Raw: []byte(`3`)},
	})
	if err == nil {
		t.Fatal("чужая операция: want error")
	}
	if got := ids("acc"); got != "a=2 c=2 " {
		t.Errorf("после ошибки: %q", got)
	}
}
