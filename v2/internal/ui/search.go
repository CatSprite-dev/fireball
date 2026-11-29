package ui

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// searchLimit — сколько бумаг поиск отдаёт окну.
const searchLimit = 20

// Found — инструмент биржи в результатах поиска. У одной бумаги бывает несколько инструментов
// в разных валютах (облигация за рубли и за юани): у них один Key, но разные UID и Currency.
// Поэтому ключ строки в окне — UID.
type Found struct {
	Key      string `json:"key"`      // ключ позиции, как в книге
	UID      string `json:"uid"`      // uid инструмента у брокера; ключ строки в окне
	Currency string `json:"currency"` // валюта инструмента: RUB, CNY, USD
	Ticker   string `json:"ticker"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`    // share, bond, etf
	Logo     string `json:"logo"`    // адрес картинки "/logos/…"; пусто — логотип не скачан, окно рисует кружок с буквой
	Color    string `json:"color"`   // фирменный цвет "#e31d24"; пусто — нет
	Mine     bool   `json:"mine"`    // бумага есть в каталоге счёта
	ForQual  bool   `json:"forQual"` // только для квалифицированных инвесторов
}

// Search ищет бумаги биржи по тикеру и имени; бумаги счёта accountID — выше при равном совпадении.
func (s *PortfolioService) Search(ctx context.Context, accountID string, query string) ([]Found, error) {
	d, err := s.current()
	if err != nil {
		return nil, err
	}
	mine := make(map[string]bool)
	for key := range ledger.ByInstrument(ledger.Filter(d.Portfolio.Events, []string{accountID}), d.Portfolio.Currencies.ByAsset) {
		mine[key] = true
	}
	return search(d.Exchange, mine, query), nil
}

// search — до searchLimit бумаг, которые брокер даёт купить, по запросу без учёта регистра:
// сначала тикер равен запросу, потом тикер начинается с запроса, потом имя содержит запрос.
// При равном совпадении бумаги из mine (ключ → есть в каталоге счёта) выше, дальше — по тикеру.
func search(entries []load.ExchangeEntry, mine map[string]bool, query string) []Found {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	type hit struct {
		entry load.ExchangeEntry
		rank  int
	}
	var hits []hit
	for _, e := range entries {
		if !e.BuyAvailable {
			continue
		}
		ticker := strings.ToLower(e.Ticker)
		switch {
		case ticker == q:
			hits = append(hits, hit{e, 0})
		case strings.HasPrefix(ticker, q):
			hits = append(hits, hit{e, 1})
		case strings.Contains(strings.ToLower(e.Name), q):
			hits = append(hits, hit{e, 2})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if c := cmp.Compare(a.rank, b.rank); c != 0 {
			return c
		}
		if am, bm := mine[a.entry.Key], mine[b.entry.Key]; am != bm {
			if am {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.entry.Ticker, b.entry.Ticker), cmp.Compare(a.entry.UID, b.entry.UID))
	})

	result := make([]Found, 0, min(len(hits), searchLimit))
	for _, h := range hits[:min(len(hits), searchLimit)] {
		e := h.entry
		f := Found{Key: e.Key, UID: e.UID, Currency: strings.ToUpper(e.Currency), Ticker: e.Ticker, Name: e.Name, Kind: e.Kind, Color: e.Color, Mine: mine[e.Key], ForQual: e.ForQual}
		if e.Logo != "" {
			f.Logo = "/logos/" + e.Logo
		}
		result = append(result, f)
	}
	return result
}
