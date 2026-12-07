package metrics

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

func TestMaxDrawdown(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	growth := func(values ...string) series.Series {
		s := make(series.Series, len(values))
		for i, v := range values {
			s[i] = series.Point{Date: day(i + 1), Value: decimal.RequireFromString(v)}
		}
		return s
	}
	checks := []struct {
		name                    string
		growth                  series.Series
		depth                   string
		peak, trough, recovered int // дни марта; 0 — нулевая дата
	}{
		// рост до 1,25 (3 марта), падение до 1,0 (5 марта) — 20 %, восстановление 7 марта (1,3 ≥ 1,25).
		// Мелкая просадка позже (1,3 → 1,2, 7,7 %) не глубже.
		{"рост, падение, восстановление", growth("1", "1.1", "1.25", "1.1", "1", "1.2", "1.3", "1.2"), "0.2", 3, 5, 7},
		// падение 1,2 → 0,9 без возврата к 1,2 — 25 %, не восстановилась.
		{"без восстановления", growth("1", "1.2", "1.05", "0.9", "1.1"), "0.25", 2, 4, 0},
		// ровно вернулась к максимуму — это восстановление.
		{"вернулась ровно к максимуму", growth("1", "0.8", "1"), "0.2", 1, 2, 3},
		// две одинаковые просадки — берётся первая.
		{"равные просадки", growth("1", "0.9", "1.2", "1.08"), "0.1", 1, 2, 3},
		{"без падений", growth("1", "1", "1.1", "1.2"), "0", 0, 0, 0},
		{"пустой ряд", nil, "0", 0, 0, 0},
	}
	date := func(d int) time.Time {
		if d == 0 {
			return time.Time{}
		}
		return day(d)
	}
	for _, c := range checks {
		got := MaxDrawdown(c.growth)
		if !got.Depth.Equal(decimal.RequireFromString(c.depth)) || !got.Peak.Equal(date(c.peak)) ||
			!got.Trough.Equal(date(c.trough)) || !got.Recovered.Equal(date(c.recovered)) {
			t.Errorf("%s: %s с %s по %s, восстановилась %s; want %s, %d, %d, %d", c.name, got.Depth,
				got.Peak.Format(time.DateOnly), got.Trough.Format(time.DateOnly), got.Recovered.Format(time.DateOnly),
				c.depth, c.peak, c.trough, c.recovered)
		}
	}
}
