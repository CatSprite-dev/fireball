package pnl

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// Position — позиция выбранных счетов: что есть сегодня и что она заработала за период.
type Position struct {
	Key      string
	Kind     ledger.InstrumentKind
	Quantity decimal.Decimal // количество сегодня
	Value    decimal.Decimal // стоимость сегодня
	Cost     decimal.Decimal // стоимость остатка сегодня по средней цене
	Paper    decimal.Decimal // изменение бумажной прибыли за период
	Realized decimal.Decimal // зафиксировано за период: сделки, комиссии, клиринг
	Income   decimal.Decimal // выплаты за период за вычетом налогов на них
}

// Profit — прибыль позиции за период: бумажная + зафиксировано + выплаты.
func (p Position) Profit() decimal.Decimal {
	return p.Paper.Add(p.Realized).Add(p.Income)
}

// Period — прибыль выбранных счетов за период. Рубли — позиция с ключом Base.
// Тождество: Σ Profit() позиций + AccountLevel + Overnight + Other = стоимость сегодня − стоимость накануне периода − Invested.
type Period struct {
	Positions    []Position      // по возрастанию ключа
	AccountLevel decimal.Decimal // комиссии и налоги без бумаги за период
	Overnight    decimal.Decimal // овернайт за период: размещения, возвраты, доход и комиссии
	Other        decimal.Decimal // «Операции по счёту» (OPERATION_TYPE_OTHER) за период
	Invested     decimal.Decimal // пополнения минус выводы за период
	Unexplained  decimal.Decimal // деньги у брокера минус наши сегодня (см. Unexplained)
	Start        decimal.Decimal // стоимость накануне периода, без поправки на расхождение
}

// For — прибыль счетов accountIDs за период с from по today: «на сегодня» минус «накануне from».
// Каждый счёт считается отдельно, строки с одним ключом складываются: так средняя цена у каждого
// счёта своя, как у брокера и налоговой — продажа на одном счёте не списывается по общей средней.
// Если у позиции нет цены или части прибыли не сходятся с изменением стоимости — ошибка:
// значит, стоимость вышла бы меньше настоящей или какой-то поток денег не попал ни в одну часть.
func For(in Input, accountIDs []string, from, today time.Time) (Period, error) {
	byKey := make(map[string]*Position)
	get := func(key string, kind ledger.InstrumentKind) *Position {
		if byKey[key] == nil {
			byKey[key] = &Position{Key: key, Kind: kind}
		}
		return byKey[key]
	}
	var period Period
	var endValue, startValue decimal.Decimal
	before := from.AddDate(0, 0, -1)

	for _, id := range accountIDs {
		events := ledger.Filter(in.Events, []string{id})
		var earlier []ledger.Event
		for _, e := range events {
			if series.Day(e.Date).Before(from) {
				earlier = append(earlier, e)
			}
		}
		end, err := atDay(in, events, today, id)
		if err != nil {
			return Period{}, err
		}
		start, err := atDay(in, earlier, before, id)
		if err != nil {
			return Period{}, err
		}
		endValue, startValue = endValue.Add(end.total), startValue.Add(start.total)

		for key, f := range end.flows {
			pos := get(key, f.Kind)
			pos.Quantity = pos.Quantity.Add(f.Quantity)
			pos.Value = pos.Value.Add(end.values[key])
			pos.Cost = pos.Cost.Add(f.Cost)

			was := start.flows[key]
			if was == nil {
				was = &ledger.Flows{}
			}
			pos.Paper = pos.Paper.Add(end.values[key].Sub(f.Cost)).Sub(start.values[key].Sub(was.Cost))
			pos.Realized = pos.Realized.Add(realized(f)).Sub(realized(was))
			pos.Income = pos.Income.Add(f.Income).Add(f.Taxes).Sub(was.Income).Sub(was.Taxes)
		}

		cash := get(in.Base, ledger.InstrumentCurrency)
		cash.Quantity = cash.Quantity.Add(end.values[in.Base])
		cash.Value = cash.Value.Add(end.values[in.Base])
		cash.Cost = cash.Cost.Add(end.values[in.Base])

		for _, e := range events {
			if series.Day(e.Date).Before(from) {
				continue
			}
			switch {
			case isMoneyInOut(e):
				period.Invested = period.Invested.Add(e.BaseAmount.Amount)
			case e.OperationKind == ledger.KindOvernight:
				period.Overnight = period.Overnight.Add(e.BaseAmount.Amount)
			case e.OperationKind == ledger.KindOther:
				period.Other = period.Other.Add(e.BaseAmount.Amount)
			case isAccountLevel(e):
				period.AccountLevel = period.AccountLevel.Add(e.BaseAmount.Amount)
			}
		}
	}

	profit := period.AccountLevel.Add(period.Overnight).Add(period.Other)
	for _, pos := range byKey {
		period.Positions = append(period.Positions, *pos)
		profit = profit.Add(pos.Profit())
	}
	slices.SortFunc(period.Positions, func(a, b Position) int { return strings.Compare(a.Key, b.Key) })
	if change := endValue.Sub(startValue).Sub(period.Invested); !profit.Equal(change) {
		return Period{}, fmt.Errorf("profit %s — %s: positions, account level, overnight and other %s, value change minus invested %s",
			from.Format(time.DateOnly), today.Format(time.DateOnly), profit.StringFixed(2), change.StringFixed(2))
	}
	period.Unexplained = Unexplained(in, accountIDs, today)
	period.Start = startValue
	return period, nil
}

// realized — зафиксированная прибыль позиции: сделки, комиссии по бумаге, клиринг (вариационная маржа, экспирация).
func realized(f *ledger.Flows) decimal.Decimal {
	return f.Realized.Add(f.Fees).Add(f.Clearing)
}

// isMoneyInOut — пополнение, вывод или перевод: это вложено, а не прибыль.
func isMoneyInOut(e ledger.Event) bool {
	switch e.OperationKind {
	case ledger.KindDeposit, ledger.KindWithdrawal, ledger.KindTransferIn, ledger.KindTransferOut:
		return true
	}
	return false
}

// isAccountLevel — комиссия или налог без бумаги: относится к счёту, а не к позиции.
func isAccountLevel(e ledger.Event) bool {
	return (e.OperationKind == ledger.KindFee || e.OperationKind == ledger.KindTax) && e.InstrumentUID == "" && e.AssetUID == ""
}

// day — позиции одного счёта на день: потоки по ключам, стоимость по ключам (рубли — под Base) и вся стоимость.
type day struct {
	flows  map[string]*ledger.Flows
	values map[string]decimal.Decimal
	total  decimal.Decimal
}

// atDay — позиции счёта accountID по событиям events и их стоимость на день d.
func atDay(in Input, events []ledger.Event, d time.Time, accountID string) (day, error) {
	flows := ledger.ByInstrument(events, in.ByAsset)
	cash := ledger.CashHistory(events, in.Base)
	rows, gaps := snapshot.Build(flows, in.Prices, in.Bonds, cash, in.Base, d, d)
	if len(gaps) > 0 {
		return day{}, fmt.Errorf("account %s: value on %s: no price for %d positions, first %s", accountID, d.Format(time.DateOnly), len(gaps), gaps[0].Key)
	}
	result := day{flows: flows, values: make(map[string]decimal.Decimal)}
	for _, r := range rows {
		result.values[r.Key] = result.values[r.Key].Add(r.Value)
		result.total = result.total.Add(r.Value)
	}
	return result, nil
}
