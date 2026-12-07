package convert

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Данные выдуманные: живых операций DIVIDEND_TRANSFER и отдельных FUNDING у автора нет.
// Описания видов — из документации брокера (Enums → OperationType): «Передача дивидендного дохода»,
// «Списание фандинга»; знак и привязку она не описывает, поэтому знак берётся из суммы как пришёл.
var transferDay = time.Date(2026, time.July, 10, 9, 0, 0, 0, time.UTC)

// book — позиции и изменение рублей за день transferDay.
func book(t *testing.T, ops []tinvest.Operation) (map[string]*ledger.Flows, decimal.Decimal) {
	t.Helper()
	events, err := ToEvents("acc", ops)
	if err != nil {
		t.Fatal(err)
	}
	for i := range events {
		events[i].BaseAmount = events[i].Amount
	}
	cash := ledger.CashHistory(events, "RUB")
	day := cash.At(transferDay.Add(12 * time.Hour)).Sub(cash.At(transferDay.Add(-12 * time.Hour)))
	return ledger.ByInstrument(events, nil), day
}

// Передача дивиденда при шорте: 100 акций проданы в шорт, в дату отсечки со счёта уходит дивиденд.
// Он ложится на позицию акции как дивиденд с минусом: уменьшает выплаты и деньги, сделки не трогает.
func TestDividendTransfer(t *testing.T) {
	for _, payment := range []string{"-3300", "3300"} {
		t.Run(payment, func(t *testing.T) {
			flows, cash := book(t, []tinvest.Operation{
				shareOp("short", "OPERATION_TYPE_SELL", "32000", "100", transferDay.AddDate(0, 0, -5)),
				shareOp("dt", typeDividendTransfer, payment, "", transferDay),
			})
			want := decimal.RequireFromString(payment)
			f := flows["sber"]
			if f == nil || f.Kind != ledger.InstrumentShare {
				t.Fatalf("позиция акции: %+v", f)
			}
			if !f.Income.Equal(want) || !f.Sold.Equal(decimal.NewFromInt(32000)) || !f.Quantity.Equal(decimal.NewFromInt(-100)) {
				t.Errorf("выплаты %s, продано %s, количество %s; want %s, 32000, −100", f.Income, f.Sold, f.Quantity, want)
			}
			if !cash.Equal(want) {
				t.Errorf("деньги за день %s, want %s", cash, want)
			}
		})
	}
}

// Фандинг по своему контракту ложится в клиринг этого фьючерса, как вармаржа, со знаком суммы.
func TestFundingOnContract(t *testing.T) {
	funding := func(id, payment string) tinvest.Operation {
		return tinvest.Operation{
			ID: id, State: stateExecuted, Type: typeFunding, Date: transferDay, Payment: rubValue(payment),
			InstrumentUID: "usdrubf-uid", InstrumentKind: "INSTRUMENT_TYPE_FUTURES",
		}
	}
	for _, payment := range []string{"-120", "45"} {
		t.Run(payment, func(t *testing.T) {
			flows, cash := book(t, []tinvest.Operation{funding("f", payment)})
			want := decimal.RequireFromString(payment)
			f := flows["usdrubf-uid"]
			if f == nil || f.Kind != ledger.InstrumentFutures || !f.Clearing.Equal(want) || !f.Income.IsZero() {
				t.Fatalf("позиция фьючерса: %+v, want клиринг %s", f, want)
			}
			if !cash.Equal(want) {
				t.Errorf("деньги за день %s, want %s", cash, want)
			}
		})
	}
}

// Фандинг, разложенный по контрактам, раскладывается так же, как вармаржа.
func TestFundingSplitsByContracts(t *testing.T) {
	op := opFromJSON(t, `{"id":"f2","type":"OPERATION_TYPE_FUNDING","state":"OPERATION_STATE_EXECUTED",
		"date":"2026-07-10T09:00:00Z","instrumentKind":"INSTRUMENT_TYPE_UNSPECIFIED",
		"payment":{"currency":"rub","units":"-90","nano":0},
		"childOperations":[
			{"instrumentUid":"usdrubf-uid","payment":{"currency":"rub","units":"-120","nano":0}},
			{"instrumentUid":"cnyrubf-uid","payment":{"currency":"rub","units":"30","nano":0}}]}`)
	flows, cash := book(t, []tinvest.Operation{op})
	for uid, want := range map[string]int64{"usdrubf-uid": -120, "cnyrubf-uid": 30} {
		if f := flows[uid]; f == nil || !f.Clearing.Equal(decimal.NewFromInt(want)) {
			t.Errorf("%s: %+v, want клиринг %d", uid, f, want)
		}
	}
	if !cash.Equal(decimal.NewFromInt(-90)) {
		t.Errorf("деньги за день %s, want −90", cash)
	}
}

// Фандинг с 00:00 по 00:30 МСК — результат прошлого дня, как вармаржа.
func TestFundingDay(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	for _, tt := range []struct {
		at, want time.Time
	}{
		{time.Date(2026, time.July, 10, 0, 10, 0, 0, msk), time.Date(2026, time.July, 9, 23, 59, 59, 0, msk)},
		{time.Date(2026, time.July, 10, 0, 30, 1, 0, msk), time.Date(2026, time.July, 10, 0, 30, 1, 0, msk)},
	} {
		op := tinvest.Operation{ID: "f", State: stateExecuted, Type: typeFunding, Date: tt.at.UTC(), Payment: rubValue("-120"), InstrumentUID: "usdrubf-uid"}
		got, err := ToEvent("acc", op)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Date.Equal(tt.want) {
			t.Errorf("%s: date = %s, want %s", tt.at, got.Date.In(msk), tt.want)
		}
	}
}

// Передача дивиденда без бумаги и фандинг без контракта — ошибка с id операции.
func TestTransferWithoutInstrument(t *testing.T) {
	dividend := shareOp("dt-empty", typeDividendTransfer, "-3300", "", transferDay)
	dividend.AssetUID = ""
	funding := tinvest.Operation{ID: "f-empty", State: stateExecuted, Type: typeFunding, Date: transferDay, Payment: rubValue("-120")}

	for _, op := range []tinvest.Operation{dividend, funding} {
		_, err := ToEvent("acc", op)
		if !errors.Is(err, ErrNoInstrument) {
			t.Errorf("%s: err = %v, want ErrNoInstrument", op.ID, err)
			continue
		}
		if !strings.HasPrefix(err.Error(), "operation "+op.ID+":") {
			t.Errorf("%s: в ошибке нет id операции: %v", op.ID, err)
		}
	}
	if _, err := ToEvents("acc", []tinvest.Operation{funding}); !errors.Is(err, ErrNoInstrument) {
		t.Errorf("ToEvents: err = %v, want ErrNoInstrument", err)
	}
}
