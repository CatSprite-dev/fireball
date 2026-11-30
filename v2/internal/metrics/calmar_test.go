package metrics

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

func TestCalmarRatio(t *testing.T) {
	start := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	growth := func(days int, values ...string) series.Series {
		s := make(series.Series, len(values))
		for i, v := range values {
			s[i] = series.Point{Date: start.AddDate(0, 0, days*i/(len(values)-1)), Value: decimal.RequireFromString(v)}
		}
		return s
	}

	// 2 года (730 дней): 1 → 1,25 → 1,0 (просадка 20 %) → 1,21. Рост 21 % за 2 года — 10 % в год;
	// 10 % / 20 % = 0,50.
	got, ok := CalmarRatio(growth(730, "1", "1.25", "1", "1.21"))
	if !ok || got.Annual.StringFixed(4) != "0.1000" || !got.Drawdown.Equal(decimal.RequireFromString("0.2")) || got.Ratio.StringFixed(2) != "0.50" {
		t.Errorf("2 года: %+v, %v; want 10 %% в год, просадка 20 %%, Калмар 0.50", got, ok)
	}
	// убыток за год при просадке — отрицательный коэффициент: 1 → 1,2 → 0,9 за 365 дней: −10 % / 25 %.
	got, ok = CalmarRatio(growth(365, "1", "1.2", "0.9"))
	if !ok || got.Ratio.StringFixed(2) != "-0.40" {
		t.Errorf("убыток: %+v, %v; want -0.40", got, ok)
	}
	// короче года — пусто, даже с просадкой.
	if _, ok := CalmarRatio(growth(182, "1", "1.25", "1", "1.21")); ok {
		t.Error("полгода: want пусто")
	}
	// без просадки — пусто.
	if _, ok := CalmarRatio(growth(730, "1", "1.1", "1.21")); ok {
		t.Error("без просадки: want пусто")
	}
	if _, ok := CalmarRatio(nil); ok {
		t.Error("пустой ряд: want пусто")
	}
}
