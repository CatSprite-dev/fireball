package pnl

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// Costs — комиссии и налоги выбранных счетов за период, в базовой валюте со знаком: списания
// с минусом, возвраты и коррекции с плюсом. «С бумагой» и «без бумаги» — по тому же правилу,
// что AccountLevel: AccountFees + OtherTaxes = Period.AccountLevel за тот же период.
type Costs struct {
	TradeFees   decimal.Decimal // комиссии с бумагой: за сделки
	AccountFees decimal.Decimal // комиссии без бумаги: обслуживание и прочее
	IncomeTaxes decimal.Decimal // налоги с бумагой: с дивидендов и купонов
	OtherTaxes  decimal.Decimal // налоги без бумаги: НДФЛ и прочие
}

// Fees — все комиссии.
func (c Costs) Fees() decimal.Decimal { return c.TradeFees.Add(c.AccountFees) }

// Taxes — все налоги.
func (c Costs) Taxes() decimal.Decimal { return c.IncomeTaxes.Add(c.OtherTaxes) }

// CostsFor — комиссии и налоги счетов accountIDs по событиям с from по today включительно.
func CostsFor(events []ledger.Event, accountIDs []string, from, today time.Time) Costs {
	var c Costs
	for _, e := range ledger.Filter(events, accountIDs) {
		if d := series.Day(e.Date); d.Before(from) || d.After(today) {
			continue
		}
		amount := e.BaseAmount.Amount
		switch e.OperationKind {
		case ledger.KindFee:
			if isAccountLevel(e) {
				c.AccountFees = c.AccountFees.Add(amount)
			} else {
				c.TradeFees = c.TradeFees.Add(amount)
			}
		case ledger.KindTax:
			if isAccountLevel(e) {
				c.OtherTaxes = c.OtherTaxes.Add(amount)
			} else {
				c.IncomeTaxes = c.IncomeTaxes.Add(amount)
			}
		}
	}
	return c
}
