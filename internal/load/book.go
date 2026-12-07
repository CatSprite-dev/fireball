package load

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// historyLead — на сколько дней раньше первой операции нужны свечи и НКД: курсы, цены и индекс
// читаются и докачиваются с этого дня.
const historyLead = 45

// book — всё, что лежит в базе, разобранное до событий: счета с операциями и портфелями,
// события в валюте операций (без курсов и без ног обмена — их добавляет assemble),
// справочник валют, инструменты из операций, uid индексов и цели Пропорций.
type book struct {
	accounts    []Account
	events      []ledger.Event
	cur         convert.Currencies
	currencies  []tinvest.Currency // справочник валют как есть: имена валют для каталога
	instruments map[string]tinvest.Instrument
	indexUIDs   map[string]string // тикер индекса → uid
	logos       map[string]bool   // имена логотипов, которые уже скачаны

	bondCurrencies map[string]string // ключ облигации → валюта номинала; нет ключа — неизвестна
	names          map[string]string // ID операции брокера → имя бумаги в ней (поле name); пустые не хранятся

	targets       map[string][]Target      // ID счёта → цели Пропорций
	targetEntries map[string]ExchangeEntry // uid инструмента из целей → карточка справочника биржи
}

// readBook — единственный путь «база → события»: его используют и Read, и синхронизация.
// У открытого счёта портфель обязателен: без него расхождение с брокером посчиталось бы от нуля.
// InheritInstruments здесь, а не после ApplyBase: он трогает только инструменты событий, не суммы.
func (l *Loader) readBook(ctx context.Context) (*book, error) {
	accounts, err := l.readAccounts(ctx)
	if err != nil {
		return nil, err
	}
	accounts = filterAccounts(accounts)
	if len(accounts) == 0 {
		return nil, errors.New("no supported accounts")
	}
	portfolios, err := l.readPortfolios(ctx)
	if err != nil {
		return nil, err
	}

	data := make([]Account, 0, len(accounts))
	ops := make(map[string][]tinvest.Operation, len(accounts))
	names := make(map[string]string)
	for _, acc := range accounts {
		if ops[acc.ID], err = l.readOperations(ctx, acc.ID); err != nil {
			return nil, err
		}
		for _, op := range ops[acc.ID] {
			if op.Name != "" {
				names[op.ID] = op.Name
			}
		}
		closed := acc.Status == string(tinvest.AccountStatusClosed)
		var portfolio *tinvest.Portfolio
		if !closed {
			portfolio = portfolios[acc.ID]
			if portfolio == nil {
				return nil, fmt.Errorf("account %s: no portfolio in store", acc.ID)
			}
		}
		data = append(data, Account{Account: acc, Closed: closed, Portfolio: portfolio})
	}

	events, err := buildEvents(data, ops)
	if err != nil {
		return nil, err
	}
	ledger.InheritInstruments(events)

	currencies, err := l.readCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	cur, err := convert.NewCurrencies(currencies)
	if err != nil {
		return nil, fmt.Errorf("currencies: %w", err)
	}
	instruments, err := l.readInstruments(ctx)
	if err != nil {
		return nil, err
	}
	indexUIDs, err := l.readIndexUIDs(ctx)
	if err != nil {
		return nil, err
	}
	logos, err := l.readLogos(ctx)
	if err != nil {
		return nil, err
	}
	targets, targetEntries, err := l.readTargets(ctx)
	if err != nil {
		return nil, err
	}
	bondCurrencies, err := l.readBondCurrencies(ctx, events, cur.ByAsset)
	if err != nil {
		return nil, err
	}
	return &book{
		accounts: data, events: events, cur: cur, currencies: currencies,
		instruments: instruments, indexUIDs: indexUIDs, logos: logos,
		bondCurrencies: bondCurrencies, targets: targets, targetEntries: targetEntries,
		names: names,
	}, nil
}

// buildEvents — события всех счетов. Операции, которые convert не умеет считать, не останавливают
// разбор: собираются все и возвращаются одной *UnsupportedError. Остальные ошибки — сразу.
func buildEvents(data []Account, ops map[string][]tinvest.Operation) ([]ledger.Event, error) {
	var all []ledger.Event
	var accountIDs []string
	var unsupported []UnsupportedOperation
	for _, d := range data {
		for _, op := range ops[d.Account.ID] {
			events, err := convert.OperationEvents(d.Account.ID, op)
			if reason := unsupportedReason(err); reason != "" {
				unsupported = append(unsupported, UnsupportedOperation{
					Account: d.Account.Name, Type: op.Type, Name: op.Description, Date: op.Date, Reason: reason,
				})
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("account %s: %w", d.Account.Name, err)
			}
			all = append(all, events...)
		}
		accountIDs = append(accountIDs, d.Account.ID)
	}
	if len(unsupported) > 0 {
		return nil, &UnsupportedError{Operations: unsupported}
	}

	selected := ledger.Filter(all, accountIDs)
	ledger.SortByDate(selected)
	return selected, nil
}

// candleUIDs — чьи свечи нужны расчёту: все инструменты бумаг из позиций, биржевые инструменты
// валют, курсы которых нужны (rateCurrencies), и индексы indexUIDs. По возрастанию uid.
func (b *book) candleUIDs(base string) []string {
	uids := make(map[string]bool)
	byKey := uidsByKey(b.events, b.cur.ByAsset)
	for key, f := range ledger.ByInstrument(b.events, b.cur.ByAsset) {
		if f.Kind == ledger.InstrumentCurrency {
			continue
		}
		for _, uid := range byKey[key] {
			uids[uid] = true
		}
	}
	for code := range b.rateCurrencies(base) {
		if instrument, ok := b.cur.Exchange[code]; ok {
			uids[instrument.UID] = true
		}
	}
	for _, uid := range b.indexUIDs {
		uids[uid] = true
	}

	result := make([]string, 0, len(uids))
	for uid := range uids {
		result = append(result, uid)
	}
	slices.Sort(result)
	return result
}

// bondUIDs — инструменты облигаций (все инструменты каждой бумаги) и день первой операции по бумаге.
func (b *book) bondUIDs() map[string]time.Time {
	firstUse := make(map[string]time.Time)
	for _, e := range b.events {
		if e.InstrumentUID == "" {
			continue
		}
		if was, ok := firstUse[e.InstrumentUID]; !ok || e.Date.Before(was) {
			firstUse[e.InstrumentUID] = e.Date
		}
	}

	result := make(map[string]time.Time)
	byKey := uidsByKey(b.events, b.cur.ByAsset)
	for key, f := range ledger.ByInstrument(b.events, b.cur.ByAsset) {
		if f.Kind != ledger.InstrumentBond {
			continue
		}
		var first time.Time
		for _, uid := range byKey[key] {
			if d, ok := firstUse[uid]; ok && (first.IsZero() || d.Before(first)) {
				first = d
			}
		}
		for _, uid := range byKey[key] {
			result[uid] = series.Day(first)
		}
	}
	return result
}

// uidsByKey — инструменты каждой позиции: сначала тот, по которому была последняя операция,
// при равных датах — по uid. Так series.Merge первой берёт свечу инструмента, которым пользуются сейчас.
func uidsByKey(events []ledger.Event, currencyByAsset map[string]string) map[string][]string {
	lastUsed := make(map[string]time.Time)
	for _, e := range events {
		if e.InstrumentUID != "" && e.Date.After(lastUsed[e.InstrumentUID]) {
			lastUsed[e.InstrumentUID] = e.Date
		}
	}

	result := make(map[string][]string)
	for uid, key := range ledger.PageKeys(events, currencyByAsset) {
		result[key] = append(result[key], uid)
	}
	for _, uids := range result {
		slices.SortFunc(uids, func(a, b string) int {
			if c := lastUsed[b].Compare(lastUsed[a]); c != 0 {
				return c
			}
			return strings.Compare(a, b)
		})
	}
	return result
}

// rateCurrencies — валюты, курсы которых нужны книге: валюты событий (neededCurrencies)
// и валюты номинала облигаций — их номинал и НКД переводятся в base.
func (b *book) rateCurrencies(base string) map[string]bool {
	needed := neededCurrencies(b.events, b.cur, base)
	for _, code := range b.bondCurrencies {
		if code != base {
			needed[code] = true
		}
	}
	return needed
}

// neededCurrencies — валюты, курсы которых нужны событиям: валюты сумм не в base и валюты-активы.
func neededCurrencies(events []ledger.Event, cur convert.Currencies, base string) map[string]bool {
	needed := make(map[string]bool)
	for _, e := range events {
		if e.Amount.Currency != base {
			needed[e.Amount.Currency] = true
		}
		if code, ok := cur.ByAsset[e.AssetUID]; ok {
			needed[code] = true
		}
	}
	return needed
}
