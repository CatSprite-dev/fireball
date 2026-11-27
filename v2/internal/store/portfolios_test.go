package store

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestPortfolios(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	at := func(h int) time.Time { return time.Date(2026, time.March, 1, h, 0, 0, 0, time.UTC) }

	got, err := s.Portfolios(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("пустая база: %v, %v", got, err)
	}

	first := Portfolio{AccountID: "2000", Raw: []byte(`{"total":1}`), FetchedAt: at(10)}
	second := Portfolio{AccountID: "1000", Raw: []byte(`{"total":2}`), FetchedAt: at(10)}
	if err := s.SavePortfolios(ctx, []Portfolio{first, second}); err != nil {
		t.Fatal(err)
	}
	checkPortfolios(t, s, []Portfolio{second, first})

	fresh := Portfolio{AccountID: "2000", Raw: []byte(`{"total":3}`), FetchedAt: at(12)}
	if err := s.SavePortfolios(ctx, []Portfolio{fresh}); err != nil {
		t.Fatal(err)
	}
	checkPortfolios(t, s, []Portfolio{second, fresh})
}

func checkPortfolios(t *testing.T, s *Store, want []Portfolio) {
	t.Helper()
	got, err := s.Portfolios(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d portfolios, want %d", len(got), len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.AccountID != w.AccountID || !bytes.Equal(g.Raw, w.Raw) || !g.FetchedAt.Equal(w.FetchedAt) {
			t.Errorf("#%d: got %s %s %s, want %s %s %s", i, g.AccountID, g.Raw, g.FetchedAt, w.AccountID, w.Raw, w.FetchedAt)
		}
	}
}
