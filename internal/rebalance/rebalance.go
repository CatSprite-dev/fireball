// Package rebalance — план покупок и продаж до целевых долей. Алгоритм бота proporcia
// (покупки на свободные деньги пропорционально недобору), расширенный продажами перевесов.
// Чистый: без сети, базы и окна; деньги — decimal.
package rebalance

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// Target — бумага с целевой долей: Weight — доля от 0 до 1, Value — стоимость сейчас, ₽,
// LotPrice — цена одного лота, ₽.
type Target struct {
	Key      string
	Weight   decimal.Decimal
	Value    decimal.Decimal
	LotPrice decimal.Decimal
}

// Input — цели (доли в сумме 1), деньги для вложения и можно ли продавать перевесы.
// Позиции, которых нет в целях, в расчёт не входят.
type Input struct {
	Targets    []Target
	Cash       decimal.Decimal
	AllowSells bool
}

// Trade — что сделать с бумагой: Lots больше нуля — купить, меньше — продать; Amount — сумма
// сделки со знаком лотов. Доли — от «всего» (бумаги из целей + деньги), до и после плана.
type Trade struct {
	Key         string
	Lots        int64
	Amount      decimal.Decimal
	ShareBefore decimal.Decimal
	ShareAfter  decimal.Decimal
}

// Plan — сделки по каждой бумаге из целей в их порядке и сдача: деньги + продажи − покупки.
type Plan struct {
	Trades   []Trade
	Leftover decimal.Decimal
}

// Build строит план. Всего = стоимость бумаг из целей + деньги; цель бумаги = всего × доля,
// разница = цель − сейчас. Положительные разницы делят деньги пропорционально размеру
// и покупают целые лоты вниз. Отрицательные без AllowSells отбрасываются, с ним — продаются
// целыми лотами вниз, и выручка добавляется к деньгам до раздела.
// Если доли в сумме 1 и перевесов нет, сумма разниц равна деньгам: каждая бумага получает
// ровно свою разницу и цели не перелетают.
// Потом второй проход по сдаче (spendLeftover): бот его не делал, он покупал каждый день и сдача
// уходила в завтра; здесь деньги вкладывают сразу, и крупная сдача оставаться не должна.
func Build(in Input) (Plan, error) {
	weights, total := decimal.Zero, in.Cash
	for _, t := range in.Targets {
		if !t.LotPrice.IsPositive() {
			return Plan{}, fmt.Errorf("%s: lot price %s must be positive", t.Key, t.LotPrice)
		}
		weights = weights.Add(t.Weight)
		total = total.Add(t.Value)
	}
	if !weights.Equal(decimal.NewFromInt(1)) {
		return Plan{}, fmt.Errorf("weights sum to %s, want 1", weights)
	}

	gaps := make([]decimal.Decimal, len(in.Targets))
	lots := make([]int64, len(in.Targets))
	money, shortfall := in.Cash, decimal.Zero
	for i, t := range in.Targets {
		gaps[i] = total.Mul(t.Weight).Sub(t.Value)
		switch {
		case gaps[i].IsPositive():
			shortfall = shortfall.Add(gaps[i])
		case gaps[i].IsNegative() && in.AllowSells:
			lots[i] = -floorLots(gaps[i].Neg(), t.LotPrice)
			money = money.Add(t.LotPrice.Mul(decimal.NewFromInt(-lots[i])))
		}
	}
	rest := money
	for i, t := range in.Targets {
		if gaps[i].IsPositive() {
			lots[i] = floorLots(allocate(gaps[i], shortfall, money), t.LotPrice)
			rest = rest.Sub(t.LotPrice.Mul(decimal.NewFromInt(lots[i])))
		}
	}
	spendLeftover(in.Targets, gaps, lots, rest)

	plan := Plan{Leftover: in.Cash}
	for i, t := range in.Targets {
		amount := t.LotPrice.Mul(decimal.NewFromInt(lots[i]))
		plan.Leftover = plan.Leftover.Sub(amount)
		plan.Trades = append(plan.Trades, Trade{
			Key:         t.Key,
			Lots:        lots[i],
			Amount:      amount,
			ShareBefore: share(t.Value, total),
			ShareAfter:  share(t.Value.Add(amount), total),
		})
	}
	return plan, nil
}

// spendLeftover — второй проход: пока можно, покупает ещё один лот той бумаге, которой больше всего
// не хватает до цели в рублях (недостача = разница − куплено), среди тех, чей лот влезает в сдачу.
// Стоп — когда недостач нет или ни один лот не влезает. Бумага может перелететь цель меньше
// чем на лот. С продажами сдача уже включает выручку. lots меняется на месте.
func spendLeftover(targets []Target, gaps []decimal.Decimal, lots []int64, money decimal.Decimal) {
	for {
		best, bestShort := -1, decimal.Zero
		for i, t := range targets {
			short := gaps[i].Sub(t.LotPrice.Mul(decimal.NewFromInt(lots[i])))
			if short.IsPositive() && t.LotPrice.LessThanOrEqual(money) && (best < 0 || short.GreaterThan(bestShort)) {
				best, bestShort = i, short
			}
		}
		if best < 0 {
			return
		}
		lots[best]++
		money = money.Sub(targets[best].LotPrice)
	}
}

// allocate — доля денег money на разницу gap (шаг AllocateCash бота). Сначала умножение, потом
// деление: у бота gap / shortfall × money, и деление с обрезанной дробью давало 3 999,99… вместо
// 4 000 — на лот меньше, хотя денег ровно на разницу.
func allocate(gap, shortfall, money decimal.Decimal) decimal.Decimal {
	if !shortfall.IsPositive() {
		return decimal.Zero
	}
	return gap.Mul(money).Div(shortfall)
}

// floorLots — сколько целых лотов по lotPrice помещается в amount (шаг LotsToBuy бота).
func floorLots(amount, lotPrice decimal.Decimal) int64 {
	return amount.Div(lotPrice).Floor().IntPart()
}

// share — доля value во «всего» total; при пустом total — 0.
func share(value, total decimal.Decimal) decimal.Decimal {
	if total.IsZero() {
		return decimal.Zero
	}
	return value.Div(total)
}
