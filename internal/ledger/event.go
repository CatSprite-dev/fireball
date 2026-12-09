package ledger

import (
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/shopspring/decimal"
)

type OperationKind string

const (
	KindDeposit         OperationKind = "deposit"      // пополнение
	KindWithdrawal      OperationKind = "withdrawal"   // вывод
	KindTransferIn      OperationKind = "transfer_in"  // перевод со своего счёта
	KindTransferOut     OperationKind = "transfer_out" // перевод на свой счёт
	KindBuy             OperationKind = "buy"
	KindSell            OperationKind = "sell"
	KindDividend        OperationKind = "dividend"
	KindCoupon          OperationKind = "coupon"
	KindRedemption      OperationKind = "redemption"       // погашение облигации
	KindAmortization    OperationKind = "amortization"     // частичное погашение номинала облигации
	KindFee             OperationKind = "fee"              // любая комиссия
	KindTax             OperationKind = "tax"              // любой налог, включая коррекцию
	KindVariationMargin OperationKind = "variation_margin" // начисление и списание вариационной маржи
	KindExpiration      OperationKind = "expiration"       // экспирация фьючерса или опциона
	KindExchange        OperationKind = "exchange"         // вторая нога обмена валюты
	// KindOvernight — овернайт: размещение, возврат с доходом, доход, комиссия. Знак суммы как пришёл.
	// Всегда на уровне счёта, не на позиции бумаги, даже если инструмент заполнен. За полный цикл
	// (размещение и возврат с доходом) сумма равна доходу. Если размещение двигает деньги, стоимость
	// на конец дня занижена до утреннего возврата (дёргаются график и TWR этого дня), итог за цикл верный.
	KindOvernight OperationKind = "overnight"
	// KindOther — «Операция по счёту» (OPERATION_TYPE_OTHER): что внутри, брокер не описывает.
	// Знак суммы как пришёл, всегда на уровне счёта, как овернайт.
	KindOther OperationKind = "other"
)

// accountOnly — событие всегда на уровне счёта: на позицию бумаги не ложится, даже если инструмент заполнен.
func accountOnly(kind OperationKind) bool {
	return kind == KindOvernight || kind == KindOther
}

type InstrumentKind string

const (
	InstrumentShare    InstrumentKind = "share"
	InstrumentBond     InstrumentKind = "bond"
	InstrumentETF      InstrumentKind = "etf"
	InstrumentCurrency InstrumentKind = "currency"
	InstrumentFutures  InstrumentKind = "futures"
	InstrumentOption   InstrumentKind = "option"
	InstrumentOther    InstrumentKind = "other"
)

// IsSecurity — бумага: акция, облигация или фонд (не валюта и не срочный рынок).
func IsSecurity(kind InstrumentKind) bool {
	switch kind {
	case InstrumentShare, InstrumentBond, InstrumentETF:
		return true
	}
	return false
}

// Event — одна операция брокера
type Event struct {
	AccountID       string
	OperationID     string
	ParentID        string
	Date            time.Time
	OperationKind   OperationKind
	InstrumentUID   string
	AssetUID        string
	InstrumentKind  InstrumentKind
	Quantity        decimal.Decimal
	Amount          money.Money
	BaseAmount      money.Money
	AccruedInterest money.Money
	// BaseAccruedInterest — НКД в базовой валюте (ApplyBase); с BaseAmount складывается только он.
	BaseAccruedInterest money.Money
}
