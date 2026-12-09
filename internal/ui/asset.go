package ui

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// Asset — карточка бумаги за период: цена и стоимость позиции по дням с накануне периода по сегодня
// и операции по ней. Цифры прибыли карточка берёт из строки Position таблицы, здесь их нет.
type Asset struct {
	Prices     []Point          `json:"prices"`     // цена одной бумаги в базовой валюте без НКД, по которой считается стоимость; дней без цены нет
	Values     []Point          `json:"values"`     // стоимость позиции на конец дня (pnl.Days); последняя точка — стоимость в таблице
	Operations []AssetOperation `json:"operations"` // операции по бумаге за период, от новых к старым
}

// AssetOperation — операция по бумаге. Деньги — в базовой валюте, строкой.
type AssetOperation struct {
	Date     string `json:"date"`     // московский день, "2006-01-02"
	Kind     string `json:"kind"`     // вид из книги: buy, sell, coupon, dividend, redemption, amortization, tax, fee…
	Account  string `json:"account"`  // название счёта
	Quantity string `json:"quantity"` // штук в сделке; не у сделок пусто
	Price    string `json:"price"`    // цена одной бумаги без НКД; не у сделок пусто
	NKD      string `json:"nkd"`      // НКД в сделке с облигацией; нет — пусто
	Amount   string `json:"amount"`   // сумма операции с НКД: плюс — деньги пришли, минус — ушли
}

// Asset — карточка бумаги key по счетам accountIDs за период period (как в Positions).
// Позиции с таким ключом на этих счетах нет — ошибка.
func (s *PortfolioService) Asset(ctx context.Context, accountIDs []string, period string, key string) (Asset, error) {
	d, err := s.current()
	if err != nil {
		return Asset{}, err
	}
	from, _, err := periodStart(period, d.Today, ledger.Filter(d.Portfolio.Events, accountIDs))
	if err != nil {
		return Asset{}, err
	}
	return asset(d, s.base, from, accountIDs, key)
}

// asset — ряды позиции key из pnl.Days, цена из load (Market.Prices, у облигаций через номинал,
// как в snapshot) и операции из книги за период.
func asset(d *load.Data, base string, from time.Time, accountIDs []string, key string) (Asset, error) {
	days, err := pnl.Days(input(d, base), accountIDs, from, d.Today)
	if err != nil {
		return Asset{}, err
	}
	daily, ok := days[key]
	if !ok {
		return Asset{}, fmt.Errorf("asset %s: no position", key)
	}
	before := from.AddDate(0, 0, -1)
	return Asset{
		Prices:     assetPrices(d.Market, key, before, d.Today),
		Values:     moneyPoints(daily.Values, before),
		Operations: assetOperations(d, accountIDs, key, from),
	}, nil
}

// assetPrices — цена одной бумаги по дням с from по today (securityPrice).
func assetPrices(m *load.Market, key string, from, today time.Time) []Point {
	var result []Point
	for day := from; !day.After(today); day = day.AddDate(0, 0, 1) {
		if price, ok := securityPrice(m, key, day); ok {
			result = append(result, Point{Date: day.Format(time.DateOnly), Value: price.StringFixed(2)})
		}
	}
	return result
}

// securityPrice — цена одной бумаги key на день day: та же, что берёт snapshot для стоимости
// (series.At по ценам позиции, у облигации — рубли из процента от номинала, без НКД). Нет цены — false.
func securityPrice(m *load.Market, key string, day time.Time) (decimal.Decimal, bool) {
	price, ok := m.Prices[key].At(day)
	if !ok {
		return decimal.Zero, false
	}
	if bond, isBond := m.Bonds[key]; isBond {
		price, _, ok = snapshot.BondPrice(price, bond, day)
		if !ok {
			return decimal.Zero, false
		}
	}
	return price.Value, true
}

// assetOperations — события книги позиции key на счетах accountIDs с from по today, от новых к старым.
// Цена сделки — сумма без НКД на штуку: НКД вычитается так же, как в ledger.ByInstrument.
func assetOperations(d *load.Data, accountIDs []string, key string, from time.Time) []AssetOperation {
	names := make(map[string]string, len(d.Portfolio.Accounts))
	for _, a := range d.Portfolio.Accounts {
		names[a.Account.ID] = a.Account.Name
	}
	events := ledger.Filter(d.Portfolio.Events, accountIDs)
	slices.SortStableFunc(events, func(a, b ledger.Event) int { return b.Date.Compare(a.Date) })

	result := []AssetOperation{}
	for _, e := range events {
		day := series.Day(e.Date)
		if day.Before(from) || day.After(d.Today) || ledger.PositionKey(e, d.Portfolio.Currencies.ByAsset) != key {
			continue
		}
		op := AssetOperation{
			Date:    day.Format(time.DateOnly),
			Kind:    string(e.OperationKind),
			Account: names[e.AccountID],
			Amount:  e.BaseAmount.Amount.StringFixed(2),
		}
		nkd := e.BaseAccruedInterest.Amount
		clean := e.BaseAmount.Amount.Sub(nkd)
		if e.OperationKind == ledger.KindBuy {
			clean = e.BaseAmount.Amount.Add(nkd).Neg()
		}
		if (e.OperationKind == ledger.KindBuy || e.OperationKind == ledger.KindSell) && !e.Quantity.IsZero() {
			op.Quantity = e.Quantity.String()
			op.Price = clean.Div(e.Quantity).StringFixed(2)
			if !nkd.IsZero() {
				op.NKD = nkd.StringFixed(2)
			}
		}
		result = append(result, op)
	}
	return result
}
