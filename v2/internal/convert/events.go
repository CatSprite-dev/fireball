package convert

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
	"github.com/shopspring/decimal"
)

var (
	ErrSkipped              = errors.New("convert: operation skipped")
	ErrUnknownOperationType = errors.New("convert: unknown operation type")
	ErrDeliveryInstrument   = errors.New("convert: delivery without underlying asset")
	ErrNoInstrument         = errors.New("convert: operation without instrument")
)

// deliveryTypes — поставка по фьючерсу. По ответу поддержки брокера это сделка с базовым активом
// («Исполнение фьючерсного контракта», Т+1), но operations.proto не говорит, какой инструмент в ней
// указан. Если фьючерс или ничего — ошибка: как сделка с фьючерсом она обнулила бы сумму, и деньги
// за акции молча пропали бы из книги.
var deliveryTypes = map[string]bool{
	"OPERATION_TYPE_DELIVERY_BUY":  true,
	"OPERATION_TYPE_DELIVERY_SELL": true,
}

const (
	typeDividendTransfer = "OPERATION_TYPE_DIVIDEND_TRANSFER"
	typeFunding          = "OPERATION_TYPE_FUNDING"
)

const stateExecuted = "OPERATION_STATE_EXECUTED"

// ToEvent переводит одну операцию брокера в событие журнала.
func ToEvent(accountID string, op tinvest.Operation) (ledger.Event, error) {
	if op.State != stateExecuted {
		return ledger.Event{}, ErrSkipped
	}

	operationKind, ok := operationKinds[op.Type]
	if !ok {
		return ledger.Event{}, fmt.Errorf("operation %s: %w: %s", op.ID, ErrUnknownOperationType, op.Type)
	}
	instrumentKind := toInstrumentKind(op.InstrumentKind)
	if deliveryTypes[op.Type] && (instrumentKind == "" || instrumentKind == ledger.InstrumentFutures ||
		op.InstrumentType == "" || strings.EqualFold(op.InstrumentType, "futures")) {
		return ledger.Event{}, fmt.Errorf("operation %s: %w: kind %q, type %q", op.ID, ErrDeliveryInstrument, op.InstrumentKind, op.InstrumentType)
	}
	// Передача дивиденда без бумаги и фандинг без контракта не легли бы ни на одну позицию:
	// деньги ушли бы, а прибыль по позициям этого не увидела бы.
	if op.Type == typeDividendTransfer && op.AssetUID == "" ||
		op.Type == typeFunding && op.InstrumentUID == "" && len(op.ChildOperations) == 0 {
		return ledger.Event{}, fmt.Errorf("operation %s: %w: type %s", op.ID, ErrNoInstrument, op.Type)
	}

	amount, err := ToMoney(op.Payment)
	if err != nil {
		return ledger.Event{}, fmt.Errorf("operation %s: payment: %w", op.ID, err)
	}
	if isFuturesTrade(operationKind, instrumentKind) {
		// У сделки с фьючерсом payment — размер контракта, а не деньги.
		// Деньги по фьючерсам двигает только вариационная маржа.
		amount = money.Money{Amount: decimal.Zero, Currency: amount.Currency}
	}

	accruedInterest, err := ToMoney(op.AccruedInt)
	if err != nil && !errors.Is(err, ErrNoValue) {
		return ledger.Event{}, fmt.Errorf("operation %s: accrued interest: %w", op.ID, err)
	}

	event := ledger.Event{
		AccountID:       accountID,
		OperationID:     op.ID,
		ParentID:        op.ParentOperationID,
		Date:            eventDate(operationKind, op.Date),
		OperationKind:   operationKind,
		InstrumentUID:   op.InstrumentUID,
		AssetUID:        op.AssetUID,
		InstrumentKind:  instrumentKind,
		Amount:          amount,
		AccruedInterest: accruedInterest,
	}

	if isTrade(operationKind) {
		quantity, err := ToDecimal(op.QuantityDone, 0)
		if err != nil {
			return ledger.Event{}, fmt.Errorf("operation %s: quantity: %w", op.ID, err)
		}
		event.Quantity = quantity
	}

	return event, nil
}

// moscow — московское время: по нему брокер отражает клиринговые операции.
var moscow = time.FixedZone("MSK", 3*60*60)

// clearingLate — сколько после полуночи МСК клиринговая операция ещё относится к прошлому дню.
const clearingLate = 30 * time.Minute

// eventDate — дата события. Вариационную маржу (цена для неё фиксируется каждый будний день в 19:00 МСК)
// и экспирацию расчётных опционов брокер отражает в клиринговую сессию с 23:50 до 00:30 МСК — так
// в документе о вармарже и в ответе поддержки. Запись с 00:00 по 00:30 включительно — результат
// предыдущего торгового дня: её дата — предыдущий день, 23:59:59 МСК, иначе она попала бы в следующий
// день и, на границе, в следующий период. Фандинг учитывается как вармаржа, правило то же.
// Остальные операции — по своей дате.
func eventDate(kind ledger.OperationKind, date time.Time) time.Time {
	if kind != ledger.KindVariationMargin && kind != ledger.KindExpiration {
		return date.UTC()
	}
	t := date.In(moscow)
	midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, moscow)
	if t.Sub(midnight) > clearingLate {
		return date.UTC()
	}
	return midnight.Add(-time.Second).UTC()
}

// ToEvents переводит операции одного счёта, пропуская неисполненные.
func ToEvents(accountID string, ops []tinvest.Operation) ([]ledger.Event, error) {
	events := make([]ledger.Event, 0, len(ops))
	for _, op := range ops {
		opEvents, err := OperationEvents(accountID, op)
		if err != nil {
			return nil, err
		}
		events = append(events, opEvents...)
	}
	return events, nil
}

// OperationEvents переводит одну операцию: обычно одно событие, вармаржа и экспирация делятся
// по контрактам. Неисполненная — ни одного события и без ошибки.
func OperationEvents(accountID string, op tinvest.Operation) ([]ledger.Event, error) {
	event, err := ToEvent(accountID, op)
	if errors.Is(err, ErrSkipped) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !isDerivativeCash(event.OperationKind) {
		return []ledger.Event{event}, nil
	}
	return splitByContracts(event, op)
}

func isDerivativeCash(kind ledger.OperationKind) bool {
	return kind == ledger.KindVariationMargin || kind == ledger.KindExpiration
}

func splitByContracts(event ledger.Event, op tinvest.Operation) ([]ledger.Event, error) {
	if len(op.ChildOperations) == 0 {
		return []ledger.Event{event}, nil
	}

	result := make([]ledger.Event, 0, len(op.ChildOperations))
	sum := decimal.Zero
	for i, ch := range op.ChildOperations {
		amount, err := ToMoney(ch.Payment)
		if err != nil {
			return nil, fmt.Errorf("operation %s: child %d: %w", op.ID, i, err)
		}
		sum = sum.Add(amount.Amount)

		child := event
		child.OperationID = fmt.Sprintf("%s:%d", op.ID, i)
		child.ParentID = op.ID
		child.InstrumentUID = ch.InstrumentUID
		child.Amount = amount
		result = append(result, child)
	}

	if !sum.Equal(event.Amount.Amount) {
		return []ledger.Event{event}, nil
	}
	return result, nil
}

func isTrade(kind ledger.OperationKind) bool {
	return kind == ledger.KindBuy || kind == ledger.KindSell
}

func isFuturesTrade(kind ledger.OperationKind, instrument ledger.InstrumentKind) bool {
	return isTrade(kind) && instrument == ledger.InstrumentFutures
}
