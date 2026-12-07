package store

import (
	"bytes"
	"context"
	"testing"
)

func TestCandles(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	got, err := s.Candles(ctx, "a", "2026-01-01", "2026-12-31")
	if err != nil || len(got) != 0 {
		t.Fatalf("пустая база: %v, %v", got, err)
	}

	candles := []Candle{
		{UID: "a", Day: "2026-03-03", Raw: []byte(`{"close":3}`)},
		{UID: "a", Day: "2026-03-01", Raw: []byte(`{"close":1}`)},
		{UID: "a", Day: "2026-03-02", Raw: []byte(`{"close":2,"isComplete":false}`)},
		{UID: "b", Day: "2026-03-02", Raw: []byte(`{"close":20}`)},
	}
	if err := s.SaveCandles(ctx, candles); err != nil {
		t.Fatal(err)
	}
	checkCandles(t, s, "a", "2026-01-01", "2026-12-31", []Candle{candles[1], candles[2], candles[0]})
	checkCandles(t, s, "a", "2026-03-02", "2026-03-02", []Candle{candles[2]})

	complete := Candle{UID: "a", Day: "2026-03-02", Raw: []byte(`{"close":2.5,"isComplete":true}`)}
	if err := s.SaveCandles(ctx, []Candle{complete}); err != nil {
		t.Fatal(err)
	}
	checkCandles(t, s, "a", "2026-01-01", "2026-12-31", []Candle{candles[1], complete, candles[0]})
	checkCandles(t, s, "b", "2026-01-01", "2026-12-31", []Candle{candles[3]})
}

func checkCandles(t *testing.T, s *Store, uid, from, to string, want []Candle) {
	t.Helper()
	got, err := s.Candles(context.Background(), uid, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%s %s—%s: got %d candles, want %d", uid, from, to, len(got), len(want))
	}
	for i := range want {
		if got[i].UID != want[i].UID || got[i].Day != want[i].Day || !bytes.Equal(got[i].Raw, want[i].Raw) {
			t.Errorf("%s #%d: got %s %s %s, want %s %s %s", uid, i, got[i].UID, got[i].Day, got[i].Raw, want[i].UID, want[i].Day, want[i].Raw)
		}
	}
}

func TestSyncStates(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	got, err := s.SyncStates(ctx, "candles")
	if err != nil || len(got) != 0 {
		t.Fatalf("пустая база: %v, %v", got, err)
	}

	states := []SyncState{
		{Source: "candles", Key: "b", SyncedTo: "2026-03-01"},
		{Source: "candles", Key: "a", SyncedTo: "2026-03-01"},
		{Source: "accrued", Key: "a", SyncedTo: "2026-02-01"},
	}
	if err := s.SaveSyncStates(ctx, states); err != nil {
		t.Fatal(err)
	}
	moved := SyncState{Source: "candles", Key: "b", SyncedTo: "2026-03-05"}
	if err := s.SaveSyncStates(ctx, []SyncState{moved}); err != nil {
		t.Fatal(err)
	}

	got, err = s.SyncStates(ctx, "candles")
	if err != nil {
		t.Fatal(err)
	}
	want := []SyncState{states[1], moved}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
