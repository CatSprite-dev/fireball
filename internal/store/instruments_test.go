package store

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestInstruments(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	at := time.Date(2026, time.March, 1, 10, 0, 0, 0, time.UTC)

	got, err := s.Instruments(ctx, "instrument")
	if err != nil || len(got) != 0 {
		t.Fatalf("пустая база: %v, %v", got, err)
	}

	usd := Instrument{UID: "usd", Kind: "currency", Raw: []byte(`{"ticker":"USD000UTSTOM"}`), FetchedAt: at}
	b := Instrument{UID: "b", Kind: "instrument", Raw: []byte(`{"ticker":"B"}`), FetchedAt: at}
	a := Instrument{UID: "a", Kind: "instrument", FetchedAt: at, NotFound: true}
	if err := s.SaveInstruments(ctx, []Instrument{usd, b, a}); err != nil {
		t.Fatal(err)
	}
	checkInstruments(t, s, "instrument", []Instrument{a, b})
	checkInstruments(t, s, "currency", []Instrument{usd})

	found := Instrument{UID: "a", Kind: "instrument", Raw: []byte(`{"ticker":"A"}`), FetchedAt: at.Add(time.Hour)}
	if err := s.SaveInstruments(ctx, []Instrument{found}); err != nil {
		t.Fatal(err)
	}
	checkInstruments(t, s, "instrument", []Instrument{found, b})
}

func checkInstruments(t *testing.T, s *Store, kind string, want []Instrument) {
	t.Helper()
	got, err := s.Instruments(context.Background(), kind)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%s: got %d instruments, want %d", kind, len(got), len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.UID != w.UID || g.Kind != w.Kind || !bytes.Equal(g.Raw, w.Raw) || !g.FetchedAt.Equal(w.FetchedAt) || g.NotFound != w.NotFound {
			t.Errorf("%s #%d: got %+v, want %+v", kind, i, g, w)
		}
	}
}
