package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
	"github.com/CatSprite-dev/fireball/v2/internal/rebalance"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// ProportionRow — строка плана Пропорций. Деньги и проценты — строкой.
type ProportionRow struct {
	Key        string `json:"key"`
	UID        string `json:"uid"` // ключ строки в окне
	Ticker     string `json:"ticker"`
	Name       string `json:"name"`
	Logo       string `json:"logo"`
	Color      string `json:"color"`
	Currency   string `json:"currency"`   // валюта инструмента: RUB, CNY, USD
	Target     string `json:"target"`     // цель, %, как сохранена
	Share      string `json:"share"`      // доля сейчас, % от «всего»: бумаги из целей + деньги
	Lots       int64  `json:"lots"`       // купить (+) или продать (−) лотов; без плана 0
	Amount     string `json:"amount"`     // сумма сделки, ₽, со знаком лотов; без плана пусто
	ShareAfter string `json:"shareAfter"` // доля после плана, %; без плана пусто
	LotPrice   string `json:"lotPrice"`   // цена лота, ₽; нет цены — пусто
	PriceDate  string `json:"priceDate"`  // день последней свечи "2006-01-02"; нет цены — пусто
	NoPrice    bool   `json:"noPrice"`    // цены ещё нет: свечи не скачаны или нет курса валюты
}

// Proportions — план Пропорций по одному счёту. Плана нет (Planned false), если сумма целей
// не 100 % (окно пишет «Итого Total %») или у какой-то цели нет цены (NoPrice у строки).
type Proportions struct {
	Rows     []ProportionRow `json:"rows"`
	Total    string          `json:"total"`    // сумма целей, %: "100", "95"
	Planned  bool            `json:"planned"`  // план построен
	Cash     string          `json:"cash"`     // деньги для вложения, ₽
	Invested string          `json:"invested"` // в бумаги уходит: деньги − сдача; без плана пусто
	Leftover string          `json:"leftover"` // сдача; без плана пусто
}

// Proportions — план покупок (и продаж перевесов, если allowSells) по целям счёта accountID.
// amount — деньги для вложения в рублях строкой; пусто — свободные рубли счёта у брокера.
// Позиции счёта вне целей в расчёт не входят: всего = бумаги из целей + деньги.
func (s *PortfolioService) Proportions(ctx context.Context, accountID string, amount string, allowSells bool) (Proportions, error) {
	d, err := s.current()
	if err != nil {
		return Proportions{}, err
	}
	if !slices.ContainsFunc(d.Portfolio.Accounts, func(a load.Account) bool { return a.Account.ID == accountID }) {
		return Proportions{}, errors.New("Нет такого счёта")
	}
	cash := d.BrokerCash[accountID]
	if a := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(amount), " ", ""), ",", "."); a != "" {
		cash, err = decimal.NewFromString(a)
		if err != nil || cash.IsNegative() {
			return Proportions{}, fmt.Errorf("Сумма %q: нужно число не меньше 0", amount)
		}
	}
	return proportions(d, s.base, accountID, cash, allowSells)
}

// proportions — план по целям счёта: стоимость позиций сегодня — как в таблице бумаг (pnl.For),
// цена лота — lotPrice, доли — проценты / 100.
func proportions(d *load.Data, base, accountID string, cash decimal.Decimal, allowSells bool) (Proportions, error) {
	p, err := pnl.For(input(d, base), []string{accountID}, d.Today, d.Today)
	if err != nil {
		return Proportions{}, err
	}
	values := make(map[string]decimal.Decimal, len(p.Positions))
	for _, pos := range p.Positions {
		values[pos.Key] = pos.Value
	}

	hundred := decimal.NewFromInt(100)
	targets := d.Targets[accountID]
	result := Proportions{Cash: cash.StringFixed(2)}
	in := rebalance.Input{Cash: cash, AllowSells: allowSells}
	total, weights, priced := cash, decimal.Zero, true
	for _, t := range targets {
		e := describe(d, t)
		row := ProportionRow{Key: t.Key, UID: t.UID, Ticker: e.Ticker, Name: e.Name, Logo: e.Logo, Color: e.Color,
			Currency: e.Currency, Target: t.Weight}
		weight := decimal.Zero
		if t.Weight != "" {
			if weight, err = decimal.NewFromString(t.Weight); err != nil {
				return Proportions{}, fmt.Errorf("target %s weight: %w", t.Key, err)
			}
		}
		price, date, ok := lotPrice(d, t, e)
		if ok {
			row.LotPrice, row.PriceDate = price.StringFixed(2), date.Format(time.DateOnly)
		} else {
			row.NoPrice, priced = true, false
		}
		weights, total = weights.Add(weight), total.Add(values[t.Key])
		in.Targets = append(in.Targets, rebalance.Target{Key: t.Key, Weight: weight.Div(hundred), Value: values[t.Key], LotPrice: price})
		result.Rows = append(result.Rows, row)
	}
	result.Total = weights.String()
	for i, t := range in.Targets {
		result.Rows[i].Share = percent(t.Value, total)
	}
	if !weights.Equal(hundred) || !priced || len(targets) == 0 {
		return result, nil
	}

	plan, err := rebalance.Build(in)
	if err != nil {
		return Proportions{}, err
	}
	for i, trade := range plan.Trades {
		row := &result.Rows[i]
		row.Lots, row.Amount = trade.Lots, trade.Amount.StringFixed(2)
		row.Share, row.ShareAfter = trade.ShareBefore.Mul(hundred).StringFixed(2), trade.ShareAfter.Mul(hundred).StringFixed(2)
	}
	result.Planned = true
	result.Invested, result.Leftover = cash.Sub(plan.Leftover).StringFixed(2), plan.Leftover.StringFixed(2)
	return result, nil
}

// percent — value от total в процентах строкой; при пустом total — 0.
func percent(value, total decimal.Decimal) string {
	if total.IsZero() {
		return decimal.Zero.StringFixed(2)
	}
	return value.Div(total).Mul(decimal.NewFromInt(100)).StringFixed(2)
}

// lotPrice — цена одного лота инструмента цели в рублях и день цены: последняя свеча × лот,
// из валюты торгов в рубли по последнему курсу. Облигация: % × номинал / 100 + НКД; для бумаги
// из книги номинал и НКД — как считает snapshot, для новой — из справочника биржи, в валюте номинала.
// false — цены нет: свечей нет, инструмента нет в справочнике или нет курса валюты.
func lotPrice(d *load.Data, t load.Target, e described) (decimal.Decimal, time.Time, bool) {
	last, ok := d.TargetPrices[t.UID]
	if !ok || !e.Found || e.Entry.Lot <= 0 || !last.Value.IsPositive() {
		return decimal.Zero, time.Time{}, false
	}
	lot := decimal.NewFromInt(int64(e.Entry.Lot))
	unit, currency := last.Value, e.Entry.Currency
	if e.Entry.Kind == load.ExchangeBond {
		if bond, ok := d.Market.Bonds[t.Key]; ok {
			if price, nkd, ok := snapshot.BondPrice(last, bond, d.Today); ok {
				return price.Value.Add(nkd).Mul(lot), last.Date, true
			}
		}
		unit = last.Value.Mul(e.Entry.Nominal).Div(decimal.NewFromInt(100)).Add(e.Entry.Aci)
		currency = e.Entry.NominalCurrency
	}
	rate, err := d.Portfolio.Rates.Rate(strings.ToUpper(currency), d.Today)
	if err != nil {
		return decimal.Zero, time.Time{}, false
	}
	return unit.Mul(rate).Mul(lot), last.Date, true
}
