// Package ui — сервисы и типы для окна: берёт текущие данные, считает период, зовёт pnl и metrics
// и переводит результат в строки. Ядро про него не знает.
package ui

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Overview — сводка портфеля для окна: стоимость на сегодня, остальное — за период. Деньги — строкой, чтобы не терять копейки во float.
type Overview struct {
	Value    string `json:"value"`    // стоимость в базовой валюте с поправкой на необъяснённое расхождение, "1044651.48"
	AsOf     string `json:"asOf"`     // день оценки, "2006-01-02"
	Invested string `json:"invested"` // пополнения минус выводы за период
	Profit   string `json:"profit"`   // стоимость сегодня минус стоимость накануне периода минус вложено за период
	Realized string `json:"realized"` // зафиксированная прибыль: сделки с комиссиями и клиринг (вариационная маржа, экспирация)
	Paper    string `json:"paper"`    // бумажная прибыль: стоимость позиций минус их стоимость остатка
	Income   string `json:"income"`   // выплаты за вычетом налогов на них
}

// Account — счёт для окна.
type Account struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Closed bool   `json:"closed"`
}

// Overview — стоимость выбранных счетов на сегодня и прибыль за период: period — как в Performance.
// Пустой список счетов — нули.
func (s *PortfolioService) Overview(ctx context.Context, accountIDs []string, period string) (Overview, error) {
	d, err := s.current()
	if err != nil {
		return Overview{}, err
	}
	from, err := periodStart(period, d.Today, ledger.Filter(d.Portfolio.Events, accountIDs))
	if err != nil {
		return Overview{}, err
	}
	return overview(d, s.base, from, accountIDs, period == "all")
}

// overview — карточки по счетам accountIDs. Стоимость поправлена на необъяснённое расхождение
// с брокером и совпадает с ним. За всё время расхождение входит и в прибыль; в другом периоде
// стоимость на начало тоже считается поправленной, и прибыль за период оно не задевает.
func overview(d *load.Data, base string, from time.Time, accountIDs []string, allTime bool) (Overview, error) {
	p, err := pnl.For(input(d, base), accountIDs, from, d.Today)
	if err != nil {
		return Overview{}, err
	}
	t := sum(p.Positions)

	parts := []decimal.Decimal{t.Paper, t.Realized, t.Income, p.AccountLevel}
	if allTime {
		parts = append(parts, p.Unexplained)
	}
	return Overview{
		Value:    t.Value.Add(p.Unexplained).StringFixed(2),
		AsOf:     d.Today.Format(time.DateOnly),
		Invested: p.Invested.StringFixed(2),
		Profit:   sumRounded(parts...).StringFixed(2),
		Realized: t.Realized.StringFixed(2),
		Paper:    t.Paper.StringFixed(2),
		Income:   t.Income.StringFixed(2),
	}, nil
}

// Accounts — счета портфеля в порядке, как у брокера.
func (s *PortfolioService) Accounts(ctx context.Context) ([]Account, error) {
	d, err := s.current()
	if err != nil {
		return nil, err
	}
	return toAccounts(d.Portfolio.Accounts), nil
}

func toAccounts(accounts []load.Account) []Account {
	result := make([]Account, 0, len(accounts))
	for _, a := range accounts {
		result = append(result, Account{
			ID:     a.Account.ID,
			Name:   a.Account.Name,
			Closed: a.Account.Status == string(tinvest.AccountStatusClosed),
		})
	}
	return result
}

// input — вход pnl из текущих данных.
func input(d *load.Data, base string) pnl.Input {
	return pnl.Input{
		Events:     d.Portfolio.Events,
		ByAsset:    d.Portfolio.Currencies.ByAsset,
		Prices:     d.Market.Prices,
		Bonds:      d.Market.Bonds,
		BrokerCash: d.BrokerCash,
		Base:       base,
	}
}

// sum — суммы позиций: стоимость и части прибыли.
func sum(positions []pnl.Position) pnl.Position {
	var t pnl.Position
	for _, p := range positions {
		t.Value = t.Value.Add(p.Value)
		t.Paper = t.Paper.Add(p.Paper)
		t.Realized = t.Realized.Add(p.Realized)
		t.Income = t.Income.Add(p.Income)
	}
	return t
}

// sumRounded — сумма частей, каждая округлена до копеек. Так прибыль в окне равна сумме частей,
// которые окно показывает, а не расходится с ней на копейку из-за округления.
func sumRounded(parts ...decimal.Decimal) decimal.Decimal {
	sum := decimal.Zero
	for _, p := range parts {
		sum = sum.Add(p.Round(2))
	}
	return sum
}
