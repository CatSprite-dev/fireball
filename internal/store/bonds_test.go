package store

import (
	"context"
	"testing"
	"time"
)

func TestBondCards(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	at := time.Date(2026, time.November, 30, 10, 0, 0, 0, time.UTC)

	// у того же uid есть карточка инструмента из операций: карточка облигации её не трогает.
	if err := s.SaveInstruments(ctx, []Instrument{{UID: "b1", Kind: "instrument", Raw: []byte(`{"ticker":"B1"}`), FetchedAt: at}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveBondCards(ctx, []BondCard{
		{UID: "b2", FetchedAt: at, NotFound: true},
		{UID: "b1", Raw: []byte(`{"nominal":{"currency":"usd"}}`), FetchedAt: at},
	}); err != nil {
		t.Fatal(err)
	}
	cards, err := s.BondCards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].UID != "b1" || string(cards[0].Raw) != `{"nominal":{"currency":"usd"}}` || cards[0].NotFound ||
		cards[1].UID != "b2" || !cards[1].NotFound || !cards[1].FetchedAt.Equal(at) {
		t.Errorf("карточки %+v", cards)
	}
	inst, err := s.Instruments(ctx, "instrument")
	if err != nil || len(inst) != 1 || string(inst[0].Raw) != `{"ticker":"B1"}` {
		t.Errorf("карточка инструмента: %+v, %v", inst, err)
	}
}
