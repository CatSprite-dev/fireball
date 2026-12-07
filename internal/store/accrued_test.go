package store

import (
	"bytes"
	"context"
	"testing"
)

func TestAccrued(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	got, err := s.Accrued(ctx, "bond", "2026-01-01", "2026-12-31")
	if err != nil || len(got) != 0 {
		t.Fatalf("пустая база: %v, %v", got, err)
	}
	if _, ok, err := s.LastAccruedDay(ctx, "bond"); ok || err != nil {
		t.Fatalf("пустая база: last ok=%v, err=%v", ok, err)
	}

	rows := []Accrued{
		{UID: "bond", Day: "2026-03-02", Raw: []byte(`{"value":2}`)},
		{UID: "bond", Day: "2026-03-01", Raw: []byte(`{"value":1}`)},
		{UID: "other", Day: "2026-03-05", Raw: []byte(`{"value":5}`)},
	}
	if err := s.SaveAccrued(ctx, rows); err != nil {
		t.Fatal(err)
	}
	checkAccrued(t, s, "bond", []Accrued{rows[1], rows[0]})

	fixed := Accrued{UID: "bond", Day: "2026-03-02", Raw: []byte(`{"value":2.5}`)}
	if err := s.SaveAccrued(ctx, []Accrued{fixed}); err != nil {
		t.Fatal(err)
	}
	checkAccrued(t, s, "bond", []Accrued{rows[1], fixed})

	last, ok, err := s.LastAccruedDay(ctx, "bond")
	if err != nil || !ok || last != "2026-03-02" {
		t.Errorf("last = %s %v %v, want 2026-03-02", last, ok, err)
	}
}

func checkAccrued(t *testing.T, s *Store, uid string, want []Accrued) {
	t.Helper()
	got, err := s.Accrued(context.Background(), uid, "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%s: got %d rows, want %d", uid, len(got), len(want))
	}
	for i := range want {
		if got[i].UID != want[i].UID || got[i].Day != want[i].Day || !bytes.Equal(got[i].Raw, want[i].Raw) {
			t.Errorf("%s #%d: got %s %s %s, want %s %s %s", uid, i, got[i].UID, got[i].Day, got[i].Raw, want[i].UID, want[i].Day, want[i].Raw)
		}
	}
}
