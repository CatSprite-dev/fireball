// Package load читает данные брокера из базы и синхронизирует базу с брокером.
// В сеть ходят Sync, Resync (всё заново через временную базу), SyncTargets (только то, чего не хватает
// целям Пропорций) и Connect (проверка токена). Read собирает из базы данные для расчётов без сети.
package load

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/fx"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// ErrNoToken — клиента брокера нет: токен ещё не задан, Sync не может ходить к брокеру.
var ErrNoToken = errors.New("no broker token")

type Loader struct {
	client atomic.Pointer[tinvest.Client] // клиент брокера; nil — токена нет, работает только Read
	st     *store.Store
	base   string
	logger *slog.Logger

	// transport — через что клиент брокера ходит в сеть; nil — транспорт tinvest по умолчанию.
	// Задают только тесты пакета: подставляют брокера.
	transport http.RoundTripper
}

// New — загрузчик над базой с базовой валютой base. Клиента брокера нет, пока не вызван
// UseToken или Connect: Read работает и без него.
func New(store *store.Store, base string, logger *slog.Logger) *Loader {
	return &Loader{st: store, base: base, logger: logger}
}

// UseToken задаёт клиент брокера с уже проверенным раньше токеном, без запроса к брокеру:
// при старте без сети сохранённый токен не должен считаться неподходящим.
func (l *Loader) UseToken(token string) {
	l.client.Store(l.newClient(token))
}

// Connect возвращает код подтверждения, если изменился набор счетов.
// Клиент меняется только после сохранения токена и успешного COMMIT.
func (l *Loader) Connect(ctx context.Context, token, confirmation string, save func() (func() error, error)) (string, error) {
	client := l.newClient(token)
	accounts, err := client.GetAccounts(ctx, tinvest.AccountStatusAll)
	if err != nil {
		return "", fmt.Errorf("check token: %w", err)
	}
	if len(filterAccounts(accounts)) == 0 {
		return "", errors.New("нет доступных счетов")
	}
	old, err := l.readAccounts(ctx)
	if err != nil {
		return "", err
	}
	before, after := accountIDs(old), accountIDs(accounts)
	if len(before) > 0 && !slices.Equal(before, after) {
		// Подтверждение относится к обоим наборам, включая исчезающие счета.
		code := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q %q", before, after))))
		if code != confirmation {
			return code, nil
		}
		if err := l.resync(ctx, nil, client, after, save); err != nil {
			return "", err
		}
	} else {
		if confirmation != "" {
			return "", ErrAccountsChanged
		}
		pending, err := l.st.TokenChangePending(ctx)
		if err != nil {
			return "", err
		}
		restore, err := save()
		if err != nil {
			return "", err
		}
		if pending {
			if err := l.st.ConfirmToken(ctx); err != nil {
				if restore != nil {
					err = errors.Join(err, restore())
				}
				return "", err
			}
		}
	}
	l.client.Store(client)
	return "", nil
}

// newClient — клиент брокера с токеном token, через transport, если он задан.
func (l *Loader) newClient(token string) *tinvest.Client {
	if l.transport == nil {
		return tinvest.New(token, l.logger)
	}
	return tinvest.New(token, l.logger, tinvest.WithTransport(l.transport))
}

// Connected — задан ли клиент брокера.
func (l *Loader) Connected() bool { return l.client.Load() != nil }

// api — текущий клиент брокера; Sync вызывает его только после проверки на nil.
func (l *Loader) api() *tinvest.Client { return l.client.Load() }

// IndexTickers — индексы, которые собираются в данные и с которыми окно умеет сравнивать.
var IndexTickers = []string{"MCFTR", "RUSFARIND", "RGBITR", "RUCBTRNS"}

// Data — неизменяемые данные для расчётов. После Read не меняются:
// новые данные собираются заново и подменяют старые целиком.
type Data struct {
	Portfolio  *Portfolio
	Market     *Market
	Indexes    map[string]series.Series   // тикер индекса → значения по торговым дням; индекса может не быть
	BrokerCash map[string]decimal.Decimal // ID счёта → деньги в базовой валюте у брокера; у закрытого 0
	Catalog    map[string]CatalogEntry    // ключ позиции → тикер, имя, логотип, цвет
	// OperationNames — имя бумаги, которой нет в каталоге (брокер не находит инструмент): поле name
	// её последней сделки, без сделок — последней операции с именем. Нет имени — нет записи.
	OperationNames map[string]string
	Exchange       []ExchangeEntry     // справочник биржи: акции, облигации, фонды; пусто, пока не скачан
	Targets        map[string][]Target // ID счёта → цели Пропорций в сохранённом порядке
	// TargetPrices — последняя свеча каждого инструмента из целей: цена закрытия в валюте торгов,
	// у облигаций — в % от номинала; дата — день свечи. Свечей нет — нет и записи.
	TargetPrices map[string]series.Point
	SyncedAt     time.Time // начало последней удачной синхронизации с брокером; нулевое — её ещё не было
	Today        time.Time // день, на который собраны данные
}

// Account — счёт и последний портфель брокера по нему; у закрытого счёта (Closed) портфеля нет.
// Из портфеля берутся деньги у брокера (Data.BrokerCash) и сверка в cmd/fireball; окно его не читает.
type Account struct {
	Account   tinvest.Account
	Closed    bool
	Portfolio *tinvest.Portfolio
}

// CatalogEntry — как показывать позицию в окне.
type CatalogEntry struct {
	Ticker string
	Name   string
	Logo   string // имя файла логотипа в базе (store.LogoImage); пусто — логотипа нет или он ещё не скачан
	Color  string // фирменный цвет брокера, "#e31d24"; пусто — нет
}

// Portfolio — все счета и книга событий в базовой валюте.
type Portfolio struct {
	Accounts   []Account
	Events     []ledger.Event
	Currencies convert.Currencies
	Rates      *fx.Rates
}

// Market — цены и номиналы с НКД по ключам позиций.
type Market struct {
	Prices map[string]series.Series // цена позиции по дням; у облигаций — в % от номинала
	Bonds  map[string]snapshot.Bond // номинал и НКД облигаций по дням — для перевода % в рубли
}
