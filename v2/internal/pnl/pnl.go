// Package pnl — прибыль и убытки выбранных счетов: по позициям за период,
// стоимость по дням с поправкой на расхождение, расхождение с брокером.
// Не знает ни про загрузку, ни про брокера, ни про окно: получает всё готовым в Input.
package pnl

import (
	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/snapshot"
)

// Input — всё, что нужно для расчёта: события всех счетов в базовой валюте, цены и облигации
// по ключам позиций, рубли у брокера по счетам.
type Input struct {
	Events     []ledger.Event
	ByAsset    map[string]string          // assetUid → код валюты: ключи валютных позиций
	Prices     map[string]series.Series   // цена позиции по дням; у облигаций — в % от номинала
	Bonds      map[string]snapshot.Bond   // номинал и НКД облигаций по дням
	BrokerCash map[string]decimal.Decimal // ID счёта → деньги в базовой валюте у брокера; у закрытого 0; нет записи — нет данных
	Base       string
}
