// Package load — загрузка данных брокера: счета, операции, курсы, цены, индекс.
// Вместе с tinvest ходит в сеть; остальные пакеты получают данные готовыми.
package load

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/fx"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

type Loader struct {
	client *tinvest.Client
	st     *store.Store
	base   string
	logger *slog.Logger
}

// New — загрузчик с клиентом брокера, базой, базовой валютой base и логгером.
func New(client *tinvest.Client, store *store.Store, base string, logger *slog.Logger) *Loader {
	return &Loader{client: client, st: store, base: base, logger: logger}
}

// Account — счёт с операциями и портфелем; у закрытого счёта портфеля нет.
type Account struct {
	Account    tinvest.Account
	Operations []tinvest.Operation
	Portfolio  *tinvest.Portfolio
}

// Portfolio — все счета и книга событий в базовой валюте.
type Portfolio struct {
	Accounts   []Account
	Events     []ledger.Event
	Currencies convert.Currencies
	Rates      *fx.Rates
}

// readPortfolio — счета, операции, валюты и курсы; события книги уже в базовой валюте. Счета — из базы.
func (l *Loader) readPortfolio(ctx context.Context) (*Portfolio, error) {
	start := time.Now()

	accounts, err := l.readAccounts(ctx)
	if err != nil {
		return nil, err
	}

	accounts = filterAccounts(accounts)
	if len(accounts) == 0 {
		return nil, errors.New("no supported accounts")
	}

	data, err := l.loadAccounts(ctx, accounts)
	if err != nil {
		return nil, fmt.Errorf("load accounts: %w", err)
	}

	events, err := buildEvents(data)
	if err != nil {
		return nil, err
	}

	currencies, err := l.readCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	cur, err := convert.NewCurrencies(currencies)
	if err != nil {
		return nil, fmt.Errorf("currencies: %w", err)
	}

	rates, err := l.loadRates(ctx, cur, events)
	if err != nil {
		return nil, fmt.Errorf("load rates: %w", err)
	}
	if err := ledger.ApplyBase(events, rates); err != nil {
		return nil, err
	}
	ledger.InheritInstruments(events)
	events = ledger.AddCurrencyLegs(events, cur.ByAsset)

	l.logger.Info("loaded", "accounts", len(data), "events", len(events), "duration", time.Since(start))
	return &Portfolio{Accounts: data, Events: events, Currencies: cur, Rates: rates}, nil
}

// loadAccounts — счета с операциями и последним портфелем из базы. У открытого счёта портфель обязателен:
// без него расхождение с брокером посчиталось бы от нуля.
func (l *Loader) loadAccounts(ctx context.Context, accounts []tinvest.Account) ([]Account, error) {
	portfolios, err := l.readPortfolios(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]Account, 0, len(accounts))
	for _, acc := range accounts {
		ops, err := l.readOperations(ctx, acc.ID)
		if err != nil {
			return nil, err
		}
		var portfolio *tinvest.Portfolio
		if acc.Status != string(tinvest.AccountStatusClosed) {
			portfolio = portfolios[acc.ID]
			if portfolio == nil {
				return nil, fmt.Errorf("account %s: no portfolio in store", acc.ID)
			}
		}
		results = append(results, Account{Account: acc, Operations: ops, Portfolio: portfolio})
	}
	return results, nil
}

// storedEvents — события и справочник валют из базы для синхронизации: та же цепочка, что в readPortfolio,
// но без перевода в базовую валюту — для решения, что докачивать, нужны только инструменты событий.
func (l *Loader) storedEvents(ctx context.Context) ([]ledger.Event, convert.Currencies, error) {
	accounts, err := l.readAccounts(ctx)
	if err != nil {
		return nil, convert.Currencies{}, err
	}
	var data []Account
	for _, acc := range filterAccounts(accounts) {
		ops, err := l.readOperations(ctx, acc.ID)
		if err != nil {
			return nil, convert.Currencies{}, err
		}
		data = append(data, Account{Account: acc, Operations: ops})
	}
	events, err := buildEvents(data)
	if err != nil {
		return nil, convert.Currencies{}, err
	}
	currencies, err := l.readCurrencies(ctx)
	if err != nil {
		return nil, convert.Currencies{}, err
	}
	cur, err := convert.NewCurrencies(currencies)
	if err != nil {
		return nil, convert.Currencies{}, fmt.Errorf("currencies: %w", err)
	}
	ledger.InheritInstruments(events)
	return ledger.AddCurrencyLegs(events, cur.ByAsset), cur, nil
}

func buildEvents(data []Account) ([]ledger.Event, error) {
	var all []ledger.Event
	var accountIDs []string
	for _, d := range data {
		events, err := convert.ToEvents(d.Account.ID, d.Operations)
		if err != nil {
			return nil, fmt.Errorf("account %s: %w", d.Account.Name, err)
		}
		all = append(all, events...)
		accountIDs = append(accountIDs, d.Account.ID)
	}

	selected := ledger.Filter(all, accountIDs)
	ledger.SortByDate(selected)
	return selected, nil
}

// neededCurrencies — валюты, курсы которых нужны событиям: валюты сумм не в base и валюты-активы;
// earliest — дата самого раннего события.
func neededCurrencies(events []ledger.Event, cur convert.Currencies, base string) (needed map[string]bool, earliest time.Time) {
	needed = make(map[string]bool)
	for _, e := range events {
		if earliest.IsZero() || e.Date.Before(earliest) {
			earliest = e.Date
		}
		if e.Amount.Currency != base {
			needed[e.Amount.Currency] = true
		}
		if code, ok := cur.ByAsset[e.AssetUID]; ok {
			needed[code] = true
		}
	}
	return needed, earliest
}

func (l *Loader) loadRates(ctx context.Context, cur convert.Currencies, events []ledger.Event) (*fx.Rates, error) {
	needed, earliest := neededCurrencies(events, cur, l.base)
	if len(needed) == 0 {
		return fx.New(l.base, nil), nil
	}

	from := earliest.AddDate(0, 0, -45)
	to := time.Now()

	points := make(map[string]series.Series, len(needed))
	for currency := range needed {
		instrument, ok := cur.Exchange[currency]
		if !ok {
			return nil, fmt.Errorf("no exchange instrument for currency %s", currency)
		}

		candles, err := l.readCandles(ctx, instrument.UID, from, to)
		if err != nil {
			return nil, fmt.Errorf("candles %s: %w", currency, err)
		}

		currencyPoints, err := convert.ToPoints(candles, instrument.Nominal)
		if err != nil {
			return nil, fmt.Errorf("points %s: %w", currency, err)
		}
		points[currency] = currencyPoints
	}

	return fx.New(l.base, points), nil
}
