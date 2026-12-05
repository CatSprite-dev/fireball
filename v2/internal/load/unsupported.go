package load

import (
	"errors"
	"fmt"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
)

// Почему операцию не посчитать (UnsupportedOperation.Reason).
const (
	ReasonUnknownType  = "unknown_type"  // вид операции convert не знает
	ReasonNoInstrument = "no_instrument" // передача дивиденда без бумаги, фандинг без контракта
	ReasonDelivery     = "delivery"      // поставка по фьючерсу с фьючерсом или без инструмента
)

// UnsupportedOperation — операция, которую не посчитать: без неё прибыль и стоимость были бы неверны.
type UnsupportedOperation struct {
	Account string    // название счёта
	Type    string    // тип операции из API, "OPERATION_TYPE_INPUT_SECURITIES"
	Name    string    // название операции у брокера (description); пусто — нет
	Date    time.Time // дата операции
	Reason  string    // Reason*
}

// UnsupportedError — в базе есть операции, которые не посчитать; Read возвращает её вместо данных.
// Operations — все такие операции всех счетов, в порядке счетов и операций в базе.
type UnsupportedError struct {
	Operations []UnsupportedOperation
}

func (e *UnsupportedError) Error() string {
	first := e.Operations[0]
	return fmt.Sprintf("%d unsupported operations, first: account %s, %s %s (%s)",
		len(e.Operations), first.Account, first.Type, first.Date.Format(time.DateOnly), first.Reason)
}

// unsupportedReason — Reason* для ошибки convert, если операцию не посчитать; иначе пусто.
func unsupportedReason(err error) string {
	switch {
	case errors.Is(err, convert.ErrUnknownOperationType):
		return ReasonUnknownType
	case errors.Is(err, convert.ErrNoInstrument):
		return ReasonNoInstrument
	case errors.Is(err, convert.ErrDeliveryInstrument):
		return ReasonDelivery
	}
	return ""
}
