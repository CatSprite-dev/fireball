package ledger

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/money"
)

type BaseConverter interface {
	ToBase(m money.Money, date time.Time) (money.Money, error)
}

// ApplyBase переводит сумму и НКД каждого события в базовую валюту по курсу дня операции.
// Нулевой НКД не переводится: ноль в базовой валюте.
func ApplyBase(events []Event, conv BaseConverter) error {
	for i := range events {
		e := &events[i]
		amountBase, err := conv.ToBase(e.Amount, e.Date)
		if err != nil {
			return fmt.Errorf("operation %s: %w", e.OperationID, err)
		}
		e.BaseAmount = amountBase
		e.BaseAccruedInterest = money.Money{Amount: decimal.Zero, Currency: amountBase.Currency}
		if e.AccruedInterest.Amount.IsZero() {
			continue
		}
		nkdBase, err := conv.ToBase(e.AccruedInterest, e.Date)
		if err != nil {
			return fmt.Errorf("operation %s: accrued interest: %w", e.OperationID, err)
		}
		e.BaseAccruedInterest = nkdBase
	}
	return nil
}
