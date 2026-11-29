package store

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestLogos(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	at := time.Date(2026, time.March, 1, 10, 0, 0, 0, time.UTC)

	if got, err := s.LogoStates(ctx); err != nil || len(got) != 0 {
		t.Fatalf("пустая база: %v, %v", got, err)
	}
	if _, ok, err := s.LogoImage(ctx, "a.png"); ok || err != nil {
		t.Fatalf("пустая база: ok=%v, err=%v", ok, err)
	}

	logos := []Logo{
		{Name: "b.png", Image: []byte("png-b"), FetchedAt: at},
		{Name: "a.png", FetchedAt: at, NotFound: true},
	}
	if err := s.SaveLogos(ctx, logos); err != nil {
		t.Fatal(err)
	}
	states, err := s.LogoStates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 2 || states[0].Name != "a.png" || !states[0].NotFound || states[1].Name != "b.png" || states[1].NotFound || !states[1].FetchedAt.Equal(at) {
		t.Errorf("states = %+v", states)
	}
	if img, ok, err := s.LogoImage(ctx, "b.png"); err != nil || !ok || !bytes.Equal(img, []byte("png-b")) {
		t.Errorf("b.png: %q %v %v", img, ok, err)
	}
	if _, ok, err := s.LogoImage(ctx, "a.png"); ok || err != nil {
		t.Errorf("a.png не найден у брокера: ok=%v, err=%v", ok, err)
	}

	found := Logo{Name: "a.png", Image: []byte("png-a"), FetchedAt: at.Add(time.Hour)}
	if err := s.SaveLogos(ctx, []Logo{found}); err != nil {
		t.Fatal(err)
	}
	if img, ok, err := s.LogoImage(ctx, "a.png"); err != nil || !ok || !bytes.Equal(img, []byte("png-a")) {
		t.Errorf("a.png после перезаписи: %q %v %v", img, ok, err)
	}
}
