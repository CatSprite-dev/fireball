package pnl

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
)

// Unexplained — деньги в базовой валюте у брокера минус наши на конец дня today, по счетам accountIDs.
// Сравниваются только деньги: так видно операции, которых брокер не отдал в API (например, налог
// при закрытии ИИС). Счёт без записи в BrokerCash пропускается: нет данных — не ноль рублей.
func Unexplained(in Input, accountIDs []string, today time.Time) decimal.Decimal {
	total := decimal.Zero
	for _, id := range accountIDs {
		broker, ok := in.BrokerCash[id]
		if !ok {
			continue
		}
		ours := ledger.CashHistory(ledger.Filter(in.Events, []string{id}), in.Base).At(series.EndOfDay(today))
		total = total.Add(broker.Sub(ours))
	}
	return total
}
