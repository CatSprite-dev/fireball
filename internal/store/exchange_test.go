package store

import (
	"context"
	"testing"
	"time"
)

func TestReplaceExchange(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	at := time.Date(2026, time.November, 1, 10, 0, 0, 0, time.UTC)

	uids := func(kind string) []string {
		t.Helper()
		items, err := s.Exchange(ctx, kind)
		if err != nil {
			t.Fatal(err)
		}
		var result []string
		for _, it := range items {
			if it.Kind != kind {
				t.Errorf("%s: вид %q", it.UID, it.Kind)
			}
			result = append(result, it.UID+"="+string(it.Raw))
		}
		return result
	}

	if err := s.ReplaceExchange(ctx, "share", []ExchangeItem{
		{UID: "s2", Raw: []byte(`{"v":1}`), FetchedAt: at},
		{UID: "s1", Raw: []byte(`{"v":1}`), FetchedAt: at},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceExchange(ctx, "bond", []ExchangeItem{{UID: "b1", Raw: []byte(`{"v":1}`), FetchedAt: at}}); err != nil {
		t.Fatal(err)
	}

	// s1 сняли с торгов, s2 обновилась, s3 новая: список акций заменяется целиком, облигации остаются.
	if err := s.ReplaceExchange(ctx, "share", []ExchangeItem{
		{UID: "s3", Raw: []byte(`{"v":2}`), FetchedAt: at.Add(time.Hour)},
		{UID: "s2", Raw: []byte(`{"v":2}`), FetchedAt: at.Add(time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	if got := uids("share"); len(got) != 2 || got[0] != `s2={"v":2}` || got[1] != `s3={"v":2}` {
		t.Errorf("акции = %v", got)
	}
	if got := uids("bond"); len(got) != 1 || got[0] != `b1={"v":1}` {
		t.Errorf("облигации = %v", got)
	}

	items, err := s.Exchange(ctx, "share")
	if err != nil {
		t.Fatal(err)
	}
	if !items[0].FetchedAt.Equal(at.Add(time.Hour)) {
		t.Errorf("fetched_at = %v", items[0].FetchedAt)
	}

	if err := s.ReplaceExchange(ctx, "bond", nil); err != nil {
		t.Fatal(err)
	}
	if got := uids("bond"); len(got) != 0 {
		t.Errorf("облигации после пустого списка = %v", got)
	}
}
