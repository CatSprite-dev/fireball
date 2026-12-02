package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
	"github.com/CatSprite-dev/fireball/v2/internal/rebalance"
)

// ProportionRow — строка плана Пропорций. Деньги и проценты — строкой.
// Доли — от всего счёта, как карточка «Стоимость» на «Обзоре»: все бумаги, валюта и деньги.
type ProportionRow struct {
	Key        string `json:"key"`
	UID        string `json:"uid"` // ключ строки в окне
	Ticker     string `json:"ticker"`
	Name       string `json:"name"`
	Logo       string `json:"logo"`
	Color      string `json:"color"`
	Currency   string `json:"currency"`   // валюта инструмента: RUB, CNY, USD
	Target     string `json:"target"`     // цель среди целей, %, как сохранена; у позиции вне целей — "0"
	Share      string `json:"share"`      // доля от всего счёта сегодня, %
	Lots       int64  `json:"lots"`       // купить (+) или продать (−) лотов; без плана 0
	Amount     string `json:"amount"`     // сумма сделки, ₽, со знаком лотов; без плана пусто
	ShareAfter string `json:"shareAfter"` // доля от всего счёта после плана, %; без плана пусто
	LotPrice   string `json:"lotPrice"`   // цена лота, ₽; нет цены — пусто
	PriceDate  string `json:"priceDate"`  // день цены "2006-01-02"; нет цены — пусто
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
	// Excluded — позиции счёта вне целей, которые не продаются и с продажами: валюта, фьючерсы и опционы,
	// бумаги без цены или недоступные для продажи. Тикеры; без продаж — пусто.
	Excluded []string `json:"excluded"`
}

// Proportions — план покупок по целям счёта accountID. Без allowSells позиции вне целей
// не участвуют: всего = бумаги из целей + деньги. С allowSells к целям приводится весь счёт:
// перевесы продаются, а позиции вне целей идут с долей 0 и продаются целиком (сколько влезает лотов).
// amount — своя сумма в рублях строкой, это новые деньги на счёт; пусто — свободные рубли счёта у брокера.
func (s *PortfolioService) Proportions(ctx context.Context, accountID string, amount string, allowSells bool) (Proportions, error) {
	d, err := s.current()
	if err != nil {
		return Proportions{}, err
	}
	if !slices.ContainsFunc(d.Portfolio.Accounts, func(a load.Account) bool { return a.Account.ID == accountID }) {
		return Proportions{}, errors.New("Нет такого счёта")
	}
	cash, deposit := d.BrokerCash[accountID], decimal.Zero
	if a := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(amount), " ", ""), ",", "."); a != "" {
		deposit, err = decimal.NewFromString(a)
		if err != nil || deposit.IsNegative() {
			return Proportions{}, fmt.Errorf("Сумма %q: нужно число не меньше 0", amount)
		}
		cash = deposit
	}
	return proportions(d, s.base, accountID, cash, deposit, allowSells)
}

// proportions — план по целям счёта: стоимость позиций сегодня — как в таблице бумаг (pnl.For),
// цена лота — из load (Data.TargetLotPrice, Data.SellLot), доли целей — проценты / 100.
// deposit — новые деньги на счёт (своя сумма), с ними счёт после плана больше; свободные деньги
// уже в стоимости счёта. Сдача остаётся деньгами на счёте, продажи стоимость счёта не меняют.
func proportions(d *load.Data, base, accountID string, cash, deposit decimal.Decimal, allowSells bool) (Proportions, error) {
	p, err := pnl.For(input(d, base), []string{accountID}, d.Today, d.Today)
	if err != nil {
		return Proportions{}, err
	}
	values := make(map[string]decimal.Decimal, len(p.Positions))
	for _, pos := range p.Positions {
		values[pos.Key] = pos.Value
	}
	account := p.Totals(false).Value

	hundred := decimal.NewFromInt(100)
	targets := d.Targets[accountID]
	result := Proportions{Cash: cash.StringFixed(2)}
	in := rebalance.Input{Cash: cash, AllowSells: allowSells}
	weights, priced := decimal.Zero, true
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
		price, ok := d.TargetLotPrice(t)
		if ok {
			row.LotPrice, row.PriceDate = price.Value.StringFixed(2), price.Date.Format(time.DateOnly)
		} else {
			row.NoPrice, priced = true, false
		}
		weights = weights.Add(weight)
		in.Targets = append(in.Targets, rebalance.Target{Key: t.Key, Weight: weight.Div(hundred), Value: values[t.Key], LotPrice: price.Value})
		result.Rows = append(result.Rows, row)
	}
	result.Total = weights.String()

	if allowSells {
		outside, excluded := outsidePositions(d, base, targets, p.Positions)
		for _, o := range outside {
			in.Targets = append(in.Targets, rebalance.Target{Key: o.row.Key, Weight: decimal.Zero, Value: o.value, LotPrice: o.lotPrice})
			result.Rows = append(result.Rows, o.row)
		}
		result.Excluded = excluded
	}
	for i, t := range in.Targets {
		result.Rows[i].Share = percent(t.Value, account)
	}
	if !weights.Equal(hundred) || !priced || len(targets) == 0 {
		return result, nil
	}

	plan, err := rebalance.Build(in)
	if err != nil {
		return Proportions{}, err
	}
	after := account.Add(deposit)
	for i, trade := range plan.Trades {
		row := &result.Rows[i]
		row.Lots, row.Amount = trade.Lots, trade.Amount.StringFixed(2)
		row.ShareAfter = percent(in.Targets[i].Value.Add(trade.Amount), after)
	}
	result.Planned = true
	result.Invested, result.Leftover = cash.Sub(plan.Leftover).StringFixed(2), plan.Leftover.StringFixed(2)
	return result, nil
}

// outside — позиция счёта вне целей, которая пойдёт в план с долей 0.
type outside struct {
	row      ProportionRow
	value    decimal.Decimal
	lotPrice decimal.Decimal
}

// outsidePositions — открытые позиции счёта, которых нет в целях: какие можно продать (по убыванию
// стоимости) и тикеры тех, что не участвуют. Деньги в базовой валюте — это деньги, не позиция.
func outsidePositions(d *load.Data, base string, targets []load.Target, positions []pnl.Position) ([]outside, []string) {
	var result []outside
	var excluded []string
	for _, pos := range positions {
		if pos.Key == base || pos.Quantity.IsZero() ||
			slices.ContainsFunc(targets, func(t load.Target) bool { return t.Key == pos.Key }) {
			continue
		}
		ticker := pos.Key
		if c, ok := d.Catalog[pos.Key]; ok && c.Ticker != "" {
			ticker = c.Ticker
		}
		switch pos.Kind {
		case ledger.InstrumentShare, ledger.InstrumentBond, ledger.InstrumentETF:
		default:
			excluded = append(excluded, ticker)
			continue
		}
		sell, ok := d.SellLot(pos.Key)
		if !ok || pos.Quantity.IsNegative() {
			excluded = append(excluded, ticker)
			continue
		}
		entry := sell.Entry
		row := ProportionRow{Key: pos.Key, UID: entry.UID, Ticker: entry.Ticker, Name: entry.Name, Color: entry.Color,
			Currency: strings.ToUpper(entry.Currency), Target: "0", LotPrice: sell.Price.Value.StringFixed(2), PriceDate: sell.Price.Date.Format(time.DateOnly)}
		if entry.Logo != "" {
			row.Logo = "/logos/" + entry.Logo
		}
		result = append(result, outside{row: row, value: pos.Value, lotPrice: sell.Price.Value})
	}
	slices.SortFunc(result, func(a, b outside) int {
		return cmp.Or(b.value.Cmp(a.value), cmp.Compare(a.row.Ticker, b.row.Ticker))
	})
	slices.Sort(excluded)
	return result, excluded
}

// percent — value от total в процентах строкой; при пустом total — 0.
func percent(value, total decimal.Decimal) string {
	if total.IsZero() {
		return decimal.Zero.StringFixed(2)
	}
	return value.Div(total).Mul(decimal.NewFromInt(100)).StringFixed(2)
}
