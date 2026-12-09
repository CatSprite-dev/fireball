package metrics

import (
	"math"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// Calmar — коэффициент Калмара по ряду роста: годовая доходность / максимальная просадка.
type Calmar struct {
	Annual   decimal.Decimal // годовой рост: 0.1 — 10 % в год
	Drawdown decimal.Decimal // максимальная просадка (MaxDrawdown): 0.2 — 20 %
	Ratio    decimal.Decimal // Annual / Drawdown
}

// AnnualGrowth — годовой рост по ряду growth с первой по последнюю точку: (последняя / первая)^(365 / дней) − 1.
// false — ряд короче года (годовые по короткому отрезку вводят в заблуждение) или первая точка не положительная.
// Степень — во float64: это показатель, а не деньги.
func AnnualGrowth(growth series.Series) (decimal.Decimal, bool) {
	if len(growth) < 2 {
		return decimal.Decimal{}, false
	}
	first, last := growth[0], growth[len(growth)-1]
	days := last.Date.Sub(first.Date).Hours() / 24
	if days < 365 || !first.Value.IsPositive() {
		return decimal.Decimal{}, false
	}
	total, _ := last.Value.Div(first.Value).Float64()
	return decimal.NewFromFloat(math.Pow(total, 365/days) - 1), true
}

// CalmarRatio — коэффициент Калмара по ряду роста growth (например, TWR): AnnualGrowth / максимальная просадка.
// false — ряд короче года или просадки не было (делить не на что).
func CalmarRatio(growth series.Series) (Calmar, bool) {
	annual, ok := AnnualGrowth(growth)
	if !ok {
		return Calmar{}, false
	}
	dd := MaxDrawdown(growth)
	if dd.Depth.IsZero() {
		return Calmar{}, false
	}
	return Calmar{Annual: annual, Drawdown: dd.Depth, Ratio: annual.Div(dd.Depth)}, true
}
