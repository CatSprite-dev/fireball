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
	MWR string `json:"mwr"` // доходность, взвешенная по деньгам, % годовых; пусто, если не посчитать или отрезок короче года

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
	// Пусто, если таких дней меньше года (minAnnualDays) или просадки не было.
	Calmar    string `json:"calmar"`    // "0.32"
	TWRAnnual string `json:"twrAnnual"` // годовой TWR, %: "10.00"; пусто на отрезке короче года
}

// Metrics — показатели счетов accountIDs за период period (periodStart).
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
	from, _, err := periodStart(period, today, events)
	if err != nil {
		return Metrics{}, err
	}
	// Ряд с накануне периода, как TWR в «Итого» таблицы бумаг: те же дни, что прибыль за период.
	before := from.AddDate(0, 0, -1)
	_, values, err := pnl.Values(input(d, base), accountIDs, before, today)
	if err != nil {
		return Metrics{}, err
	}
	// Годовые — только на отрезке от года (GIPS: доходность короче года в годовые не переводится).
	// Отрезок — с начала периода или с первой операции, если она позже; для «Всё время» — вся история.
	active := activeFrom(events, from)
	annual := !today.Before(active.AddDate(0, 0, minAnnualDays))

	var result Metrics
	if annual {
		if r, err := metrics.MWR(values, ledger.NetDeposits(events), before, today); err == nil {
			result.MWR = decimal.NewFromFloat(r * 100).StringFixed(2)
		}
	}

	costs := pnl.CostsFor(d.Portfolio.Events, accountIDs, from, today)
	result.Fees, result.TradeFees, result.AccountFees = costs.Fees().StringFixed(2), costs.TradeFees.StringFixed(2), costs.AccountFees.StringFixed(2)
	result.Taxes, result.IncomeTaxes, result.OtherTaxes = costs.Taxes().StringFixed(2), costs.IncomeTaxes.StringFixed(2), costs.OtherTaxes.StringFixed(2)

	in, out := ledger.DepositsAndWithdrawals(events)
	growth := metrics.TWR(values, in, out, before, today)
	dd := metrics.MaxDrawdown(growth)
	result.Drawdown = dd.Depth.Neg().Mul(decimal.NewFromInt(100)).StringFixed(2)
	if !dd.Depth.IsZero() {
		result.DrawdownPeak, result.DrawdownTrough = dd.Peak.Format(time.DateOnly), dd.Trough.Format(time.DateOnly)
		if !dd.Recovered.IsZero() {
			result.DrawdownRecovered = dd.Recovered.Format(time.DateOnly)
		}
	}
	// Годовые — с накануне периода, если счёт уже был (иначе теряется рост первого дня);
	// с первой операции, если она не раньше начала: до неё портфеля нет, пустой день занизил бы годовые.
	start := active
	if activeFrom(events, before).Before(from) {
		start = before
	}
	yearly := since(growth, start)
	if a, ok := metrics.AnnualGrowth(yearly); annual && ok {
		result.TWRAnnual = a.Mul(decimal.NewFromInt(100)).StringFixed(2)
	}
	if c, ok := metrics.CalmarRatio(yearly); annual && ok {
		result.Calmar = c.Ratio.StringFixed(2)
	}
	return result, nil
}

// minAnnualDays — короче скольких дней отрезок не переводится в годовые (MWR, годовой TWR, Калмар).
const minAnnualDays = 365

// periodStart — первый день периода и признак «всё время»: одно место разбора кода периода для всех методов.
// "7d", "1m", "3m", "6m", "12m", "5y" — столько назад от сегодня; "ytd" — 1 января текущего года;
// "all" — день первой операции, нет операций — сегодня.
func periodStart(period string, today time.Time, events []ledger.Event) (from time.Time, allTime bool, err error) {
	switch period {
	case "7d":
		return today.AddDate(0, 0, -7), false, nil
	case "1m":
		return today.AddDate(0, -1, 0), false, nil
	case "3m":
		return today.AddDate(0, -3, 0), false, nil
	case "6m":
		return today.AddDate(0, -6, 0), false, nil
	case "ytd":
		return time.Date(today.Year(), time.January, 1, 0, 0, 0, 0, today.Location()), false, nil
	case "12m":
		return today.AddDate(-1, 0, 0), false, nil
	case "5y":
		return today.AddDate(-5, 0, 0), false, nil
	case "all":
		if first := ledger.FirstDay(events); !first.IsZero() && first.Before(today) {
			return first, true, nil
		}
		return today, true, nil
	}
	return time.Time{}, false, fmt.Errorf("unknown period %q", period)
}

// growthPercent — рост в процентах: (рост − 1) × 100, 1.155 → 15.5.
func growthPercent(growth decimal.Decimal) decimal.Decimal {
	return growth.Sub(decimal.NewFromInt(1)).Mul(decimal.NewFromInt(100))
}

// activeFrom — с какого дня у счетов есть что считать: начало периода from или первая операция events,
// если она позже. Пустые дни до первой операции не растягивают годовой рост: счёт, открытый
// 2 года назад, в периоде «5 лет» — годовые по 2 годам, а не по 5.
func activeFrom(events []ledger.Event, from time.Time) time.Time {
	if first := ledger.FirstDay(events); first.After(from) {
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
