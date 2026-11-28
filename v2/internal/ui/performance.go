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

// Performance — доходность выбранных счетов за период и сравнение с индексом.
// Проценты — строкой с двумя знаками ("-10.53").
type Performance struct {
	From        string `json:"from"`        // начало периода, "2006-01-02"
	TWR         string `json:"twr"`         // доходность, взвешенная по времени, % за период
	MWR         string `json:"mwr"`         // доходность, взвешенная по деньгам, % годовых; пусто, если не посчитать
	Index       string `json:"index"`       // рост индекса, % с CompareFrom (или From) по сегодня
	VsIndex     string `json:"vsIndex"`     // TWR минус рост индекса за тот же отрезок, п.п.
	CompareFrom string `json:"compareFrom"` // день, с которого идёт сравнение, если индекс начинается позже From; иначе пусто
}

// Performance — TWR, MWR и сравнение с индексом по счетам accountIDs.
// period: "1m", "3m", "6m", "12m", "5y" или "all" — с первой операции выбранных счетов.
func (s *PortfolioService) Performance(ctx context.Context, accountIDs []string, period, index string) (Performance, error) {
	d, err := s.current()
	if err != nil {
		return Performance{}, err
	}
	values, ok := d.Indexes[index]
	if !ok {
		return Performance{}, fmt.Errorf("index %s is not available from the broker", index)
	}
	return performance(d, values, s.base, accountIDs, period)
}

func performance(d *load.Data, index series.Series, base string, accountIDs []string, period string) (Performance, error) {
	today := d.Today
	events := ledger.Filter(d.Portfolio.Events, accountIDs)
	from, err := periodStart(period, today, events)
	if err != nil {
		return Performance{}, err
	}

	_, values, err := pnl.Values(input(d, base), accountIDs, from, today)
	if err != nil {
		return Performance{}, err
	}
	in, out := ledger.DepositsAndWithdrawals(events)

	result := Performance{
		From: from.Format(time.DateOnly),
		TWR:  growthPercent(metrics.TWR(values, in, out, from, today)).StringFixed(2),
	}
	if r, err := metrics.MWR(values, ledger.NetDeposits(events), from, today); err == nil {
		result.MWR = decimal.NewFromFloat(r * 100).StringFixed(2)
	}

	cmpFrom := metrics.CompareStart(index, from)
	if cmpFrom.After(from) {
		result.CompareFrom = cmpFrom.Format(time.DateOnly)
	}
	indexGrowth := growthPercent(metrics.TWR(index, nil, nil, cmpFrom, today))
	twrCmp := growthPercent(metrics.TWR(values, in, out, cmpFrom, today))
	result.Index = indexGrowth.StringFixed(2)
	result.VsIndex = twrCmp.Sub(indexGrowth).StringFixed(2)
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
