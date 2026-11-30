package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/metrics"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// Metrics — «Другие показатели» выбранных счетов за период: всё с первого дня периода, от индекса
// не зависит. Деньги и проценты — строкой с двумя знаками.
type Metrics struct {
	MWR string `json:"mwr"` // доходность, взвешенная по деньгам, % годовых; пусто, если не посчитать

	// Комиссии и налоги за период, ₽ со знаком: списания с минусом, возвраты с плюсом.
	Fees        string `json:"fees"`        // все комиссии
	TradeFees   string `json:"tradeFees"`   // за сделки (с бумагой)
	AccountFees string `json:"accountFees"` // без бумаги: обслуживание и прочее
	Taxes       string `json:"taxes"`       // все налоги
	IncomeTaxes string `json:"incomeTaxes"` // с выплат (с бумагой)
	OtherTaxes  string `json:"otherTaxes"`  // НДФЛ и прочие без бумаги

	// Максимальная просадка по ряду TWR с первого дня периода.
	Drawdown          string `json:"drawdown"`          // %, со знаком минус: "-12.34"; "0.00" — падений не было
	DrawdownPeak      string `json:"drawdownPeak"`      // день максимума перед падением; пусто — падений не было
	DrawdownTrough    string `json:"drawdownTrough"`    // день дна
	DrawdownRecovered string `json:"drawdownRecovered"` // день, когда рост вернулся к максимуму; пусто — не вернулся

	// Коэффициент Калмара: годовой TWR / |макс. просадка|, по тому же ряду, что просадка, но годовой рост —
	// по дням с первой операции выбранных счетов, если она позже начала периода (activeFrom).
	// Пусто, если таких дней меньше года или просадки не было.
	Calmar       string `json:"calmar"`       // "0.32"
	CalmarAnnual string `json:"calmarAnnual"` // годовой TWR, %: "10.00"
}

// Metrics — показатели счетов accountIDs за период period: "1m", "3m", "6m", "12m", "5y" или "all" —
// с первой операции выбранных счетов.
func (s *PortfolioService) Metrics(ctx context.Context, accountIDs []string, period string) (Metrics, error) {
	d, err := s.current()
	if err != nil {
		return Metrics{}, err
	}
	return indicators(d, s.base, accountIDs, period)
}

func indicators(d *load.Data, base string, accountIDs []string, period string) (Metrics, error) {
	today := d.Today
	events := ledger.Filter(d.Portfolio.Events, accountIDs)
	from, err := periodStart(period, today, events)
	if err != nil {
		return Metrics{}, err
	}
	_, values, err := pnl.Values(input(d, base), accountIDs, from, today)
	if err != nil {
		return Metrics{}, err
	}

	var result Metrics
	if r, err := metrics.MWR(values, ledger.NetDeposits(events), from, today); err == nil {
		result.MWR = decimal.NewFromFloat(r * 100).StringFixed(2)
	}

	costs := pnl.CostsFor(d.Portfolio.Events, accountIDs, from, today)
	result.Fees, result.TradeFees, result.AccountFees = costs.Fees().StringFixed(2), costs.TradeFees.StringFixed(2), costs.AccountFees.StringFixed(2)
	result.Taxes, result.IncomeTaxes, result.OtherTaxes = costs.Taxes().StringFixed(2), costs.IncomeTaxes.StringFixed(2), costs.OtherTaxes.StringFixed(2)

	in, out := ledger.DepositsAndWithdrawals(events)
	growth := metrics.TWR(values, in, out, from, today)
	dd := metrics.MaxDrawdown(growth)
	result.Drawdown = dd.Depth.Neg().Mul(decimal.NewFromInt(100)).StringFixed(2)
	if !dd.Depth.IsZero() {
		result.DrawdownPeak, result.DrawdownTrough = dd.Peak.Format(time.DateOnly), dd.Trough.Format(time.DateOnly)
		if !dd.Recovered.IsZero() {
			result.DrawdownRecovered = dd.Recovered.Format(time.DateOnly)
		}
	}
	if c, ok := metrics.CalmarRatio(since(growth, activeFrom(events, from))); ok {
		result.Calmar, result.CalmarAnnual = c.Ratio.StringFixed(2), c.Annual.Mul(decimal.NewFromInt(100)).StringFixed(2)
	}
	return result, nil
}

// periodStart — первый день периода. Для "all" — день первой операции; нет операций — сегодня.
func periodStart(period string, today time.Time, events []ledger.Event) (time.Time, error) {
	switch period {
	case "1m":
		return today.AddDate(0, -1, 0), nil
	case "3m":
		return today.AddDate(0, -3, 0), nil
	case "6m":
		return today.AddDate(0, -6, 0), nil
	case "12m":
		return today.AddDate(-1, 0, 0), nil
	case "5y":
		return today.AddDate(-5, 0, 0), nil
	case "all":
		first := today
		for _, e := range events {
			if day := series.Day(e.Date); day.Before(first) {
				first = day
			}
		}
		return first, nil
	}
	return time.Time{}, fmt.Errorf("unknown period %q", period)
}

// growthPercent — последняя точка ряда роста в процентах: 1.155 → 15.5.
func growthPercent(growth series.Series) decimal.Decimal {
	return growth[len(growth)-1].Value.Sub(decimal.NewFromInt(1)).Mul(decimal.NewFromInt(100))
}

// activeFrom — с какого дня у счетов есть что считать: начало периода from или первая операция events,
// если она позже. Пустые дни до первой операции не растягивают годовой рост: счёт, открытый
// 2 года назад, в периоде «5 лет» — годовые по 2 годам, а не по 5.
func activeFrom(events []ledger.Event, from time.Time) time.Time {
	first := time.Time{}
	for _, e := range events {
		if d := series.Day(e.Date); first.IsZero() || d.Before(first) {
			first = d
		}
	}
	if first.After(from) {
		return first
	}
	return from
}

// since — точки ряда s с дня from.
func since(s series.Series, from time.Time) series.Series {
	for i, p := range s {
		if !p.Date.Before(from) {
			return s[i:]
		}
	}
	return nil
}
