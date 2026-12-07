package metrics

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// Drawdown — самое глубокое падение ряда роста от предыдущего максимума.
type Drawdown struct {
	Depth     decimal.Decimal // доля падения от максимума: 0.12 — минус 12 %; 0 — падений не было
	Peak      time.Time       // день максимума перед падением
	Trough    time.Time       // день дна
	Recovered time.Time       // первый день после дна, когда ряд снова дошёл до максимума; нулевое — не дошёл
}

// MaxDrawdown — максимальная просадка ряда роста growth (например, TWR): 1 − дно / максимум до него.
// При равных просадках — первая. Ряд без падений — Depth 0 и нулевые даты.
func MaxDrawdown(growth series.Series) Drawdown {
	var result Drawdown
	var peak series.Point
	for i, p := range growth {
		if i == 0 || p.Value.GreaterThan(peak.Value) {
			peak = p
			continue
		}
		if !peak.Value.IsPositive() {
			continue
		}
		if depth := decimal.NewFromInt(1).Sub(p.Value.Div(peak.Value)); depth.GreaterThan(result.Depth) {
			result = Drawdown{Depth: depth, Peak: peak.Date, Trough: p.Date}
		}
	}
	if result.Depth.IsZero() {
		return result
	}
	top, _ := growth.At(result.Peak)
	for _, p := range growth {
		if p.Date.After(result.Trough) && p.Value.GreaterThanOrEqual(top.Value) {
			result.Recovered = p.Date
			break
		}
	}
	return result
}
