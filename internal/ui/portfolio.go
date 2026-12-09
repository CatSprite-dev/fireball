// Package ui — сервисы и типы для окна. Держит текущие load.Data и обновляет их в фоне
// (Sync или Resync, потом Read), подключает брокера по токену. Считает период, зовёт pnl и metrics,
// ищет бумаги в справочнике биржи, хранит цели Пропорций и строит план через rebalance.
// Результат отдаёт строками. Ядро про ui не знает.
package ui

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
)

// Overview — сводка портфеля для окна: стоимость на сегодня, остальное — за период. Деньги — строкой, чтобы не терять копейки во float.
type Overview struct {
	Value    string `json:"value"`    // стоимость в базовой валюте с поправкой на необъяснённое расхождение, "1044651.48"
	AsOf     string `json:"asOf"`     // день оценки, "2006-01-02"
	From     string `json:"from"`     // первый день периода, "2006-01-02"; за всё время — день первой операции выбранных счетов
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
	from, allTime, err := periodStart(period, d.Today, ledger.Filter(d.Portfolio.Events, accountIDs))
	if err != nil {
		return Overview{}, err
	}
	return overview(d, s.base, from, accountIDs, allTime)
}

// overview — карточки по счетам accountIDs. Стоимость поправлена на необъяснённое расхождение
// с брокером и совпадает с ним. За всё время расхождение входит и в прибыль; в другом периоде
// стоимость на начало тоже считается поправленной, и прибыль за период оно не задевает.
func overview(d *load.Data, base string, from time.Time, accountIDs []string, allTime bool) (Overview, error) {
	p, err := pnl.For(input(d, base), accountIDs, from, d.Today)
	if err != nil {
		return Overview{}, err
	}
	t := p.Totals(allTime)
	return Overview{
		Value:    t.Value.StringFixed(2),
		AsOf:     d.Today.Format(time.DateOnly),
		From:     from.Format(time.DateOnly),
		Invested: p.Invested.StringFixed(2),
		Profit:   sumRounded(t.Paper, t.Realized, t.Income, t.AccountLevel, t.Overnight, t.Other, t.Unexplained).StringFixed(2),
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
			Closed: a.Closed,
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

// sumRounded — сумма частей, каждая округлена до копеек. Так прибыль в окне равна сумме частей,
// которые окно показывает, а не расходится с ней на копейку из-за округления.
func sumRounded(parts ...decimal.Decimal) decimal.Decimal {
	sum := decimal.Zero
	for _, p := range parts {
		sum = sum.Add(p.Round(2))
	}
	return sum
}

// percent — доля value от total в процентах строкой; при пустом total — 0.
func percent(value, total decimal.Decimal) string {
	if total.IsZero() {
		return decimal.Zero.StringFixed(2)
	}
	return value.Div(total).Mul(decimal.NewFromInt(100)).StringFixed(2)
}

// logoURL — адрес логотипа name для окна; пусто — логотипа нет.
func logoURL(name string) string {
	if name == "" {
		return ""
	}
	return "/logos/" + name
}

// parseNumber — число, как его ввели в окне: пробелы по краям и между разрядами убираются,
// запятая — десятичная точка. text — число после этих правил; пусто — ничего не ввели.
func parseNumber(s string) (value decimal.Decimal, text string, err error) {
	text = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), " ", ""), ",", ".")
	if text == "" {
		return decimal.Zero, "", nil
	}
	value, err = decimal.NewFromString(text)
	return value, text, err
}
