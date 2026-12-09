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
	Ticker   string `json:"ticker"`   // тикер из каталога; нет в каталоге — пусто, если есть имя из операций, иначе ключ
	Name     string `json:"name"`     // имя из каталога; нет в каталоге — из операций (load.Data.OperationNames)
	Logo     string `json:"logo"`     // адрес картинки логотипа "/logos/…"; пусто — логотипа нет
	Color    string `json:"color"`    // фирменный цвет "#e31d24"; пусто — нет
	Kind     string `json:"kind"`     // группа: etf, bond, share, futures, option, currency, other
	Quantity string `json:"quantity"` // количество на сегодня
	// Только у бумаг (ledger.IsSecurity), которые есть на сегодня; у закрытых и прочих пусто.
	Average string `json:"average"` // средняя цена: вложено / количество, без НКД и комиссий
	Price   string `json:"price"`   // последняя цена одной бумаги (securityPrice), как на графике карточки; нет цены — пусто
	Closed   bool   `json:"closed"`   // количество 0
	Moved    bool   `json:"moved"`    // в периоде было движение: сделка, выплата, налог или комиссия по бумаге (pnl.Daily.Moved)
	Value    string `json:"value"`    // стоимость сегодня
	Share    string `json:"share"`    // доля от стоимости всех выбранных счетов, %
	Invested string `json:"invested"` // стоимость остатка на сегодня (по средней цене)
	Paper    string `json:"paper"`    // изменение бумажной прибыли за период
	Realized string `json:"realized"` // зафиксировано за период: сделки, комиссии, клиринг
	Income   string `json:"income"`   // выплаты за период за вычетом налогов на них
	Profit   string `json:"profit"`   // бумажная + зафиксировано + выплаты за период
	// Проценты за период, не годовые (positionReturns); только у бумаг, пусто — не посчитать.
	ROI string `json:"roi"` // прибыль / (стоимость накануне периода + покупки за период)
	TWR string `json:"twr"` // рост, взвешенный по времени; пусто и при короткой продаже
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
	// ClosedProfit — прибыль за период по закрытым позициям с движением в периоде (Moved), она входит
	// в итоги групп и таблицы; пусто, если 0. У закрытой без движения прибыли за период нет.
	ClosedProfit  string `json:"closedProfit"`
	TotalValue    string `json:"totalValue"`    // стоимость всех строк с расхождением; совпадает с карточкой «Стоимость»
	TotalInvested string `json:"totalInvested"` // сумма «Вложено» всех строк, каждая округлена до копеек
	// Итоги частей прибыли по всем строкам; совпадают с частями в карточке «Прибыль».
	TotalPaper    string `json:"totalPaper"`
	TotalRealized string `json:"totalRealized"`
	TotalIncome   string `json:"totalIncome"`
	TotalProfit   string `json:"totalProfit"` // прибыль всех строк и уровня счёта; совпадает с карточкой «Прибыль»
	// Проценты портфеля за период, не годовые (portfolioReturns); пусто — не посчитать.
	TotalROI string `json:"totalRoi"` // итоговая прибыль / (стоимость накануне периода + пополнения за период)
	TotalTWR string `json:"totalTwr"` // TWR портфеля по ряду стоимости с накануне периода
}

// GroupTotal — итог группы таблицы; Paper + Realized + Income = Profit.
type GroupTotal struct {
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Invested string `json:"invested"` // сумма «Вложено» строк группы, каждая округлена до копеек: равна сумме видимых
	Paper    string `json:"paper"`
	Realized string `json:"realized"`
	Income   string `json:"income"`
	Profit   string `json:"profit"`
	// Проценты по сумме бумаг группы (не среднее процентов строк); у групп не из бумаг пусто.
	ROI string `json:"roi"` // по всем бумагам группы
	TWR string `json:"twr"` // по бумагам без коротких продаж
}

// Positions — таблица бумаг по счетам accountIDs за период period (как в Overview).
func (s *PortfolioService) Positions(ctx context.Context, accountIDs []string, period string) (PositionTable, error) {
	d, err := s.current()
	if err != nil {
		return PositionTable{}, err
	}
	from, allTime, err := periodStart(period, d.Today, ledger.Filter(d.Portfolio.Events, accountIDs))
	if err != nil {
		return PositionTable{}, err
	}
	return positionTable(d, s.base, from, accountIDs, allTime)
}

// positionTable — строки таблицы из прибыли по позициям (pnl.For), итоги групп и таблицы.
// Проценты бумаг и групп — по рядам pnl.Days, итога — по ряду стоимости pnl.Values; все с накануне периода.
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

	days, err := pnl.Days(input(d, base), accountIDs, from, d.Today)
	if err != nil {
		return PositionTable{}, err
	}
	_, values, err := pnl.Values(input(d, base), accountIDs, from.AddDate(0, 0, -1), d.Today)
	if err != nil {
		return PositionTable{}, err
	}
	totalProfit := sumRounded(t.Paper, t.Realized, t.Income, t.AccountLevel, t.Overnight, t.Other, t.Unexplained)
	total := portfolioReturns(totalProfit, t.Start, values, ledger.Filter(d.Portfolio.Events, accountIDs), from, d.Today)
	result.TotalROI, result.TotalTWR = total.roi, total.twr

	groups := make(map[string]pnl.Position)
	// Ряды бумаг по группам: all — все бумаги (для ROI), long — без коротких продаж (для TWR).
	groupAll := make(map[string]pnl.Daily)
	groupLong := make(map[string]pnl.Daily)
	closedProfit := decimal.Zero
	// «Вложено» групп и таблицы — из округлённых строк, как sumRounded.
	invested := make(map[string]decimal.Decimal)
	totalInvested := decimal.Zero
	for _, pos := range p.Positions {
		moved := days[pos.Key].Moved()
		if pos.Quantity.IsZero() && moved {
			closedProfit = closedProfit.Add(pos.Profit())
		}
		row := Position{
			Key:      pos.Key,
			Ticker:   pos.Key,
			Kind:     string(pos.Kind),
			Quantity: pos.Quantity.String(),
			Closed:   pos.Quantity.IsZero(),
			Moved:    moved,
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
		} else if name := d.OperationNames[pos.Key]; name != "" {
			row.Ticker, row.Name = "", name
		}
		if row.Kind == "" {
			row.Kind = string(ledger.InstrumentOther)
		}
		if !t.PositionsValue.IsZero() {
			row.Share = percent(pos.Value, t.PositionsValue)
		}
		if ledger.IsSecurity(pos.Kind) && !pos.Quantity.IsZero() {
			row.Average = pos.Cost.Div(pos.Quantity).StringFixed(2)
			if price, ok := securityPrice(d.Market, pos.Key, d.Today); ok {
				row.Price = price.StringFixed(2)
			}
		}
		if ledger.IsSecurity(pos.Kind) {
			r := positionReturns(pos.Profit(), days[pos.Key])
			row.ROI, row.TWR = r.roi, r.twr
			groupAll[row.Kind] = addDaily(groupAll[row.Kind], days[pos.Key])
			if !days[pos.Key].Short {
				groupLong[row.Kind] = addDaily(groupLong[row.Kind], days[pos.Key])
			}
		}
		result.Positions = append(result.Positions, row)
		g := groups[row.Kind]
		g.Value, g.Paper = g.Value.Add(pos.Value), g.Paper.Add(pos.Paper)
		g.Realized, g.Income = g.Realized.Add(pos.Realized), g.Income.Add(pos.Income)
		groups[row.Kind] = g
		invested[row.Kind] = invested[row.Kind].Add(pos.Cost.Round(2))
		totalInvested = totalInvested.Add(pos.Cost.Round(2))
	}
	result.TotalInvested = totalInvested.StringFixed(2)
	for kind, g := range groups {
		total := GroupTotal{
			Kind:     kind,
			Value:    g.Value.StringFixed(2),
			Invested: invested[kind].StringFixed(2),
			Paper:    g.Paper.StringFixed(2),
			Realized: g.Realized.StringFixed(2),
			Income:   g.Income.StringFixed(2),
			Profit:   sumRounded(g.Paper, g.Realized, g.Income).StringFixed(2),
		}
		if all, ok := groupAll[kind]; ok {
			r := groupReturns(g.Profit(), all, groupLong[kind])
			total.ROI, total.TWR = r.roi, r.twr
		}
		result.Groups = append(result.Groups, total)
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
