package ui

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/pnl"
)

// Position — строка таблицы бумаг. Деньги и проценты — строкой.
type Position struct {
	Key      string `json:"key"`      // ключ позиции из книги
	Ticker   string `json:"ticker"`   // тикер из каталога; нет в каталоге — ключ
	Name     string `json:"name"`     // имя из каталога
	Logo     string `json:"logo"`     // адрес картинки логотипа "/logos/…"; пусто — логотипа нет
	Color    string `json:"color"`    // фирменный цвет "#e31d24"; пусто — нет
	Kind     string `json:"kind"`     // группа: etf, bond, share, futures, option, currency, other
	Quantity string `json:"quantity"` // количество на сегодня
	Closed   bool   `json:"closed"`   // количество 0
	Value    string `json:"value"`    // стоимость сегодня
	Share    string `json:"share"`    // доля от стоимости всех выбранных счетов, %
	Invested string `json:"invested"` // стоимость остатка на сегодня (по средней цене)
	Paper    string `json:"paper"`    // изменение бумажной прибыли за период
	Realized string `json:"realized"` // зафиксировано за период: сделки, комиссии, клиринг
	Income   string `json:"income"`   // выплаты за период за вычетом налогов на них
	Profit   string `json:"profit"`   // бумажная + зафиксировано + выплаты за период
}

// PositionTable — таблица бумаг: позиции, рубли отдельной строкой, то, что на уровне счёта, и итоги.
// Итоги считаются здесь: окно деньги не складывает.
type PositionTable struct {
	Positions    []Position   `json:"positions"`
	Groups       []GroupTotal `json:"groups"`       // итоги по группам, вместе с закрытыми позициями
	AccountLevel string       `json:"accountLevel"` // комиссии и налоги без бумаги за период
	Overnight    string       `json:"overnight"`    // овернайт за период; пусто, если до копеек 0
	Other        string       `json:"other"`        // «Операции по счёту» за период; пусто, если до копеек 0
	Unexplained  string       `json:"unexplained"`  // рубли у брокера минус наши — в стоимости, в любом периоде
	// UnexplainedProfit — то же расхождение в прибыли: только за всё время, иначе пусто.
	UnexplainedProfit string `json:"unexplainedProfit"`
	// ClosedProfit — прибыль за период по закрытым позициям, она входит в итоги групп и таблицы; пусто, если 0.
	ClosedProfit string `json:"closedProfit"`
	TotalValue   string `json:"totalValue"` // стоимость всех строк с расхождением; совпадает с карточкой «Стоимость»
	// Итоги частей прибыли по всем строкам; совпадают с частями в карточке «Прибыль».
	TotalPaper    string `json:"totalPaper"`
	TotalRealized string `json:"totalRealized"`
	TotalIncome   string `json:"totalIncome"`
	TotalProfit   string `json:"totalProfit"` // прибыль всех строк и уровня счёта; совпадает с карточкой «Прибыль»
}

// GroupTotal — итог группы таблицы; Paper + Realized + Income = Profit.
type GroupTotal struct {
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Paper    string `json:"paper"`
	Realized string `json:"realized"`
	Income   string `json:"income"`
	Profit   string `json:"profit"`
}

// Positions — таблица бумаг по счетам accountIDs за период period (как в Overview).
func (s *PortfolioService) Positions(ctx context.Context, accountIDs []string, period string) (PositionTable, error) {
	d, err := s.current()
	if err != nil {
		return PositionTable{}, err
	}
	from, err := periodStart(period, d.Today, ledger.Filter(d.Portfolio.Events, accountIDs))
	if err != nil {
		return PositionTable{}, err
	}
	return positionTable(d, s.base, from, accountIDs, period == "all")
}

// positionTable — строки таблицы из прибыли по позициям (pnl.For), итоги групп и таблицы.
// Необъяснённое расхождение входит в стоимость всегда, а в прибыль — только за всё время (allTime), как в overview.
// Прибыль строк, групп и итога — из округлённых частей: видимые части складываются в неё до копейки.
func positionTable(d *load.Data, base string, from time.Time, accountIDs []string, allTime bool) (PositionTable, error) {
	p, err := pnl.For(input(d, base), accountIDs, from, d.Today)
	if err != nil {
		return PositionTable{}, err
	}
	t := p.Totals(allTime)

	result := PositionTable{AccountLevel: t.AccountLevel.StringFixed(2), Unexplained: p.Unexplained.StringFixed(2)}
	result.Overnight, result.Other = nonZero(t.Overnight), nonZero(t.Other)
	if allTime {
		result.UnexplainedProfit = t.Unexplained.StringFixed(2)
	}
	result.TotalValue = t.Value.StringFixed(2)
	result.TotalProfit = sumRounded(t.Paper, t.Realized, t.Income, t.AccountLevel, t.Overnight, t.Other, t.Unexplained).StringFixed(2)
	result.TotalPaper, result.TotalRealized, result.TotalIncome = t.Paper.StringFixed(2), t.Realized.StringFixed(2), t.Income.StringFixed(2)

	groups := make(map[string]pnl.Position)
	closedProfit := decimal.Zero
	for _, pos := range p.Positions {
		if pos.Quantity.IsZero() {
			closedProfit = closedProfit.Add(pos.Profit())
		}
		row := Position{
			Key:      pos.Key,
			Ticker:   pos.Key,
			Kind:     string(pos.Kind),
			Quantity: pos.Quantity.String(),
			Closed:   pos.Quantity.IsZero(),
			Value:    pos.Value.StringFixed(2),
			Invested: pos.Cost.StringFixed(2),
			Paper:    pos.Paper.StringFixed(2),
			Realized: pos.Realized.StringFixed(2),
			Income:   pos.Income.StringFixed(2),
			Profit:   sumRounded(pos.Paper, pos.Realized, pos.Income).StringFixed(2),
		}
		if c, ok := d.Catalog[pos.Key]; ok {
			row.Ticker, row.Name, row.Color = c.Ticker, c.Name, c.Color
			row.Logo = logoURL(c.Logo)
		}
		if row.Kind == "" {
			row.Kind = string(ledger.InstrumentOther)
		}
		if !t.PositionsValue.IsZero() {
			row.Share = percent(pos.Value, t.PositionsValue)
		}
		result.Positions = append(result.Positions, row)
		g := groups[row.Kind]
		g.Value, g.Paper = g.Value.Add(pos.Value), g.Paper.Add(pos.Paper)
		g.Realized, g.Income = g.Realized.Add(pos.Realized), g.Income.Add(pos.Income)
		groups[row.Kind] = g
	}
	for kind, g := range groups {
		result.Groups = append(result.Groups, GroupTotal{
			Kind:     kind,
			Value:    g.Value.StringFixed(2),
			Paper:    g.Paper.StringFixed(2),
			Realized: g.Realized.StringFixed(2),
			Income:   g.Income.StringFixed(2),
			Profit:   sumRounded(g.Paper, g.Realized, g.Income).StringFixed(2),
		})
	}
	if !closedProfit.IsZero() {
		result.ClosedProfit = closedProfit.StringFixed(2)
	}
	return result, nil
}

// nonZero — сумма строкой; пусто, если до копеек 0: строку с такой суммой окно не рисует.
func nonZero(d decimal.Decimal) string {
	if d.Round(2).IsZero() {
		return ""
	}
	return d.StringFixed(2)
}
