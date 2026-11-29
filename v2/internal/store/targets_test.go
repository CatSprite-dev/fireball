package store

import (
	"context"
	"testing"
)

func TestSaveTargets(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	if err := s.SaveTargets(ctx, "acc1", []Target{
		{Key: "sber", UID: "sber-rub", Weight: "60"},
		{Key: "lkoh", UID: "lkoh-rub", Weight: "40"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTargets(ctx, "acc2", []Target{{Key: "sber", UID: "sber-rub", Weight: "100"}}); err != nil {
		t.Fatal(err)
	}
	// acc1 заново: порядок другой, LKOH убрали, у ОФЗ выбран юаневый инструмент, доля в середине ввода.
	if err := s.SaveTargets(ctx, "acc1", []Target{
		{Key: "ofz", UID: "ofz-cny", Weight: "33.33"},
		{Key: "sber", UID: "sber-rub", Weight: "6"},
	}); err != nil {
		t.Fatal(err)
	}
	// одна цель на бумагу: второй листинг той же бумаги в одном списке не сохраняется.
	if err := s.SaveTargets(ctx, "acc2", []Target{{Key: "ofz", UID: "ofz-cny"}, {Key: "ofz", UID: "ofz-rub"}}); err == nil {
		t.Error("две цели на одну бумагу сохранились")
	}

	got, err := s.Targets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{
		{AccountID: "acc1", Key: "ofz", UID: "ofz-cny", Weight: "33.33", Position: 0},
		{AccountID: "acc1", Key: "sber", UID: "sber-rub", Weight: "6", Position: 1},
		{AccountID: "acc2", Key: "sber", UID: "sber-rub", Weight: "100", Position: 0},
	}
	if len(got) != len(want) {
		t.Fatalf("цели %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("цель %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	if err := s.SaveTargets(ctx, "acc1", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Targets(ctx); len(got) != 1 || got[0].AccountID != "acc2" {
		t.Errorf("после пустого списка: %+v", got)
	}
}
