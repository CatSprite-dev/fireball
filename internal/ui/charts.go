package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/metrics"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// Point — точка графика. Значение — строкой с двумя знаками: рубли или проценты.
type Point struct {
	Date  string `json:"date"` // "2006-01-02"
	Value string `json:"value"`
}

// Shadow — реальная линия и её тень в индексе.
type Shadow struct {
	Actual []Point `json:"actual"`
	Shadow []Point `json:"shadow"`
	Diff   string  `json:"diff"` // реальная минус тень на последнюю дату, ₽
}

// ValueChart — стоимость выбранных счетов за период: ряд для графика «Стоимость портфеля» и начало
// для его панели. От индекса не зависит.
type ValueChart struct {
	Points []Point `json:"points"` // стоимость с поправкой на расхождение с первого дня периода; последняя точка — карточка «Стоимость»
	// Start — стоимость накануне первого дня, как в карточке «Прибыль»: Start + «Вложено» + «Прибыль» = последняя точка.
	Start     string `json:"start"`
	StartDate string `json:"startDate"` // день накануне первого дня периода
}

// Value — стоимость счетов accountIDs за период period (как в Overview).
func (s *PortfolioService) Value(ctx context.Context, accountIDs []string, period string) (ValueChart, error) {
	d, err := s.current()
	if err != nil {
		return ValueChart{}, err
	}
	from, allTime, err := periodStart(period, d.Today, ledger.Filter(d.Portfolio.Events, accountIDs))
	if err != nil {
		return ValueChart{}, err
	}
	return valueChart(d, s.base, from, accountIDs, allTime)
}

// valueChart — ряд стоимости (pnl.Values) и стоимость накануне периода (pnl.For). Накануне — как в overview:
// за всё время без поправки на расхождение (оно входит в прибыль), в другом периоде — с поправкой.
func valueChart(d *load.Data, base string, from time.Time, accountIDs []string, allTime bool) (ValueChart, error) {
	_, values, err := pnl.Values(input(d, base), accountIDs, from, d.Today)
	if err != nil {
		return ValueChart{}, err
	}
	p, err := pnl.For(input(d, base), accountIDs, from, d.Today)
	if err != nil {
		return ValueChart{}, err
	}
	return ValueChart{
		Points:    moneyPoints(values, from),
		Start:     p.Totals(allTime).Start.StringFixed(2),
		StartDate: from.AddDate(0, 0, -1).Format(time.DateOnly),
	}, nil
}

// Comparison — сравнение с индексом по дням и итоги для панели. Всё — с CompareFrom, если индекс
// начинается позже начала периода, иначе с From.
type Comparison struct {
	From           string  `json:"from"`           // начало периода, "2006-01-02"
	CompareFrom    string  `json:"compareFrom"`    // день, с которого идёт сравнение, если индекс начинается позже From; иначе пусто
	TWR            []Point `json:"twr"`            // рост портфеля, % (с накануне сравнения, см. growthStart); разница последних точек с Index — VsIndex
	Index          []Point `json:"index"`          // рост индекса, %, с того же дня, что TWR
	VsIndex        string  `json:"vsIndex"`        // рост портфеля минус рост индекса, п.п.
	ShadowTrades   Shadow  `json:"shadowTrades"`   // акции, облигации, фонды и их тень по сделкам
	ShadowDeposits Shadow  `json:"shadowDeposits"` // стоимость и тень по пополнениям
}

// Comparison — сравнение счетов accountIDs за период period с индексом index.
// Индекса нет у брокера — ошибка; стоимость (Value) и показатели (Metrics) от этого не зависят.
func (s *PortfolioService) Comparison(ctx context.Context, accountIDs []string, period, index string) (Comparison, error) {
	d, err := s.current()
	if err != nil {
		return Comparison{}, err
	}
	values, ok := d.Indexes[index]
	if !ok {
		return Comparison{}, fmt.Errorf("index %s is not available from the broker", index)
	}
	return comparison(d, values, s.base, accountIDs, period)
}

// comparison — ряды и итоги сравнения. Всё, что про стоимость портфеля, считается от ряда с поправкой
// на необъяснённое расхождение (pnl.Values); после расчёта ничего не прибавляется.
func comparison(d *load.Data, index series.Series, base string, accountIDs []string, period string) (Comparison, error) {
	today := d.Today
	events := ledger.Filter(d.Portfolio.Events, accountIDs)
	from, _, err := periodStart(period, today, events)
	if err != nil {
		return Comparison{}, err
	}
	rows, values, err := pnl.Values(input(d, base), accountIDs, from.AddDate(0, 0, -1), today)
	if err != nil {
		return Comparison{}, err
	}
	cmpFrom := metrics.CompareStart(index, from)

	var securityRows []snapshot.Row
	for _, r := range rows {
		if ledger.IsSecurity(r.Kind) {
			securityRows = append(securityRows, r)
		}
	}
	trades, income := ledger.SecurityFlows(events)
	securities, shadowTrades, err := metrics.ShadowTrades(snapshot.Total(securityRows, from, today), index, trades, income, cmpFrom, today)
	if err != nil {
		return Comparison{}, err
	}
	shadowDeposits, err := metrics.ShadowDeposits(values, index, ledger.NetDeposits(events), cmpFrom, today)
	if err != nil {
		return Comparison{}, err
	}

	in, out := ledger.DepositsAndWithdrawals(events)
	start := growthStart(index, cmpFrom)
	growth := metrics.TWR(values, in, out, start, today)
	indexGrowth := metrics.TWR(index, nil, nil, start, today)
	result := Comparison{
		From:           from.Format(time.DateOnly),
		TWR:            percentPoints(growth),
		Index:          percentPoints(indexGrowth),
		VsIndex:        growthPercent(growth[len(growth)-1].Value).Sub(growthPercent(indexGrowth[len(indexGrowth)-1].Value)).StringFixed(2),
		ShadowTrades:   toShadow(securities, shadowTrades, cmpFrom),
		ShadowDeposits: toShadow(values, shadowDeposits, cmpFrom),
	}
	if cmpFrom.After(from) {
		result.CompareFrom = cmpFrom.Format(time.DateOnly)
	}
	return result, nil
}

// growthStart — с какого дня считать рост портфеля и индекса: накануне начала сравнения cmpFrom, как
// в «Других показателях» и «Итого» таблицы бумаг, если на этот день у индекса есть значение (его последняя
// точка не позже); иначе (индекс начинается в cmpFrom) — с cmpFrom. Оба ряда — с одного дня.
func growthStart(index series.Series, cmpFrom time.Time) time.Time {
	before := cmpFrom.AddDate(0, 0, -1)
	if _, ok := index.At(before); ok {
		return before
	}
	return cmpFrom
}

// toShadow — линия и тень с дня from и разница между ними на последнюю дату.
// Разница — из значений, округлённых до копеек, как в последних точках: равна разнице их подписей ровно.
func toShadow(actual, shadow series.Series, from time.Time) Shadow {
	result := Shadow{Actual: moneyPoints(actual, from), Shadow: moneyPoints(shadow, from)}
	if len(actual) > 0 && len(shadow) > 0 {
		a, s := actual[len(actual)-1].Value.Round(2), shadow[len(shadow)-1].Value.Round(2)
		result.Diff = a.Sub(s).StringFixed(2)
	}
	return result
}

// percentPoints — ряд роста в процентах: 1.155 → "15.50".
func percentPoints(growth series.Series) []Point {
	result := make([]Point, 0, len(growth))
	for _, pt := range growth {
		result = append(result, Point{
			Date:  pt.Date.Format(time.DateOnly),
			Value: growthPercent(pt.Value).StringFixed(2),
		})
	}
	return result
}

// moneyPoints — точки ряда с дня from.
func moneyPoints(s series.Series, from time.Time) []Point {
	result := make([]Point, 0, len(s))
	for _, pt := range s {
		if pt.Date.Before(from) {
			continue
		}
		result = append(result, Point{Date: pt.Date.Format(time.DateOnly), Value: pt.Value.StringFixed(2)})
	}
	return result
}
