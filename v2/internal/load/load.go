// Package load читает данные брокера из базы и синхронизирует базу с брокером.
// В сеть ходит только Sync; Read собирает из базы данные для расчётов.
package load

import (
	"log/slog"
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

// IndexTickers — индексы, которые собираются в данные и с которыми окно умеет сравнивать.
var IndexTickers = []string{"MCFTR"}

// Data — неизменяемые данные для расчётов. После Read не меняются:
// новые данные собираются заново и подменяют старые целиком.
type Data struct {
	Portfolio  *Portfolio
	Market     *Market
	Indexes    map[string]series.Series   // тикер индекса → значения по торговым дням; индекса может не быть
	BrokerCash map[string]decimal.Decimal // ID счёта → деньги в базовой валюте у брокера; у закрытого 0
	Today      time.Time                  // день, на который собраны данные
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

// Market — цены и номиналы с НКД по ключам позиций.
type Market struct {
	Prices map[string]series.Series // цена позиции по дням; у облигаций — в % от номинала
	Bonds  map[string]snapshot.Bond // номинал и НКД облигаций по дням — для перевода % в рубли
}
