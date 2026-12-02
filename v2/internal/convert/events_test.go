package convert

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
	"github.com/shopspring/decimal"
)

func rubValue(units string) tinvest.MoneyValue {
	return tinvest.MoneyValue{Currency: "rub", Units: units}
}

func TestToEventKind(t *testing.T) {
	tests := []struct {
		name           string
		opType         string
		instrumentKind string
		wantOperation  ledger.OperationKind
		wantInstrument ledger.InstrumentKind
	}{
		{"покупка акции", "OPERATION_TYPE_BUY", "INSTRUMENT_TYPE_SHARE", ledger.KindBuy, ledger.InstrumentShare},
		{"пополнение", "OPERATION_TYPE_INPUT", "INSTRUMENT_TYPE_UNSPECIFIED", ledger.KindDeposit, ""},
		{"налог на дивиденды", "OPERATION_TYPE_DIVIDEND_TAX", "INSTRUMENT_TYPE_SHARE", ledger.KindTax, ledger.InstrumentShare},
		{"амортизация", "OPERATION_TYPE_BOND_REPAYMENT", "INSTRUMENT_TYPE_BOND", ledger.KindAmortization, ledger.InstrumentBond},
		{"покупка валюты", "OPERATION_TYPE_BUY", "INSTRUMENT_TYPE_CURRENCY", ledger.KindBuy, ledger.InstrumentCurrency},
		{"покупка фьючерса", "OPERATION_TYPE_BUY", "INSTRUMENT_TYPE_FUTURES", ledger.KindBuy, ledger.InstrumentFutures},
		{"комиссия по опциону", "OPERATION_TYPE_BROKER_FEE", "INSTRUMENT_TYPE_OPTION", ledger.KindFee, ledger.InstrumentOption},
		{"вариационная маржа", "OPERATION_TYPE_ACCRUING_VARMARGIN", "INSTRUMENT_TYPE_UNSPECIFIED", ledger.KindVariationMargin, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			op := tinvest.Operation{
				State:          stateExecuted,
				Type:           tt.opType,
				InstrumentKind: tt.instrumentKind,
				Payment:        rubValue("100"),
				QuantityDone:   "1",
			}
			got, err := ToEvent("acc", op)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.OperationKind != tt.wantOperation {
				t.Errorf("operation kind = %q, want %q", got.OperationKind, tt.wantOperation)
			}
			if got.InstrumentKind != tt.wantInstrument {
				t.Errorf("instrument kind = %q, want %q", got.InstrumentKind, tt.wantInstrument)
			}
		})
	}
}

func TestToInstrumentKind(t *testing.T) {
	tests := []struct {
		in   string
		want ledger.InstrumentKind
	}{
		{"INSTRUMENT_TYPE_BOND", ledger.InstrumentBond},
		{"INSTRUMENT_TYPE_CURRENCY", ledger.InstrumentCurrency},
		{"INSTRUMENT_TYPE_FUTURES", ledger.InstrumentFutures},
		{"INSTRUMENT_TYPE_UNSPECIFIED", ""},
		{"", ""},
		{"INSTRUMENT_TYPE_SP", ledger.InstrumentOther},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := toInstrumentKind(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestToEventFuturesTradeHasNoMoney(t *testing.T) {
	// Покупка 5 фьючерсов Si-9.26 с живого счёта: payment −409 040 — это размер контракта.
	buy := tinvest.Operation{
		State:          stateExecuted,
		Type:           "OPERATION_TYPE_BUY",
		InstrumentKind: "INSTRUMENT_TYPE_FUTURES",
		Payment:        rubValue("-409040"),
		QuantityDone:   "5",
	}
	got, err := ToEvent("acc", buy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.Amount.Amount.IsZero() || got.Amount.Currency != "RUB" {
		t.Errorf("amount = %s %s, want 0 RUB", got.Amount.Amount, got.Amount.Currency)
	}
	if got.Quantity.String() != "5" {
		t.Errorf("quantity = %s, want 5", got.Quantity)
	}

	// Вариационная маржа — настоящие деньги, её не трогаем.
	margin := tinvest.Operation{
		State:   stateExecuted,
		Type:    "OPERATION_TYPE_ACCRUING_VARMARGIN",
		Payment: rubValue("2885"),
	}
	got, err = ToEvent("acc", margin)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Amount.Amount.String() != "2885" {
		t.Errorf("margin amount = %s, want 2885", got.Amount.Amount)
	}
}

func TestToEventSkipsNotExecuted(t *testing.T) {
	for _, state := range []string{"OPERATION_STATE_CANCELED", "OPERATION_STATE_PROGRESS"} {
		t.Run(state, func(t *testing.T) {
			op := tinvest.Operation{State: state, Type: "OPERATION_TYPE_BUY", Payment: rubValue("100")}
			_, err := ToEvent("acc", op)
			if !errors.Is(err, ErrSkipped) {
				t.Fatalf("want ErrSkipped, got %v", err)
			}
		})
	}
}

func TestToEventUnknownType(t *testing.T) {
	op := tinvest.Operation{State: stateExecuted, Type: "OPERATION_TYPE_SOMETHING_NEW", Payment: rubValue("100")}
	_, err := ToEvent("acc", op)
	if !errors.Is(err, ErrUnknownOperationType) {
		t.Fatalf("want ErrUnknownOperationType, got %v", err)
	}
}

func TestToEventFields(t *testing.T) {
	moscow := time.FixedZone("MSK", 3*60*60)
	op := tinvest.Operation{
		State:             stateExecuted,
		Type:              "OPERATION_TYPE_COUPON",
		ID:                "op-1",
		ParentOperationID: "parent-1",
		InstrumentUID:     "uid-1",
		Date:              time.Date(2026, 10, 6, 9, 20, 0, 0, moscow),
		Payment:           rubValue("1911"),
	}

	got, err := ToEvent("acc-1", op)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.AccountID != "acc-1" || got.OperationID != "op-1" ||
		got.ParentID != "parent-1" || got.InstrumentUID != "uid-1" {
		t.Fatalf("fields copied wrong: %+v", got)
	}

	wantDate := time.Date(2026, 10, 6, 6, 20, 0, 0, time.UTC)
	if !got.Date.Equal(wantDate) || got.Date.Location() != time.UTC {
		t.Fatalf("date = %v, want %v in UTC", got.Date, wantDate)
	}
}

func TestToEventAmounts(t *testing.T) {
	// Продажа Эталон-Финанс 002Р-03 с живого счёта: payment уже включает НКД.
	sell := tinvest.Operation{
		State:        stateExecuted,
		Type:         "OPERATION_TYPE_SELL",
		Payment:      rubValue("100789"),
		AccruedInt:   rubValue("279"),
		QuantityDone: "100",
	}
	got, err := ToEvent("acc", sell)
	if err != nil {
		t.Fatalf("sell: unexpected error: %v", err)
	}
	if got.Amount.Amount.String() != "100789" || got.AccruedInterest.Amount.String() != "279" ||
		got.Quantity.String() != "100" {
		t.Fatalf("sell: got amount %s, accrued %s, quantity %s",
			got.Amount.Amount, got.AccruedInterest.Amount, got.Quantity)
	}
	if got.Amount.Currency != "RUB" {
		t.Fatalf("sell: currency = %q, want RUB", got.Amount.Currency)
	}

	// Комиссия за эту продажу: нет НКД и нет количества — это не ошибка.
	fee := tinvest.Operation{
		State:   stateExecuted,
		Type:    "OPERATION_TYPE_BROKER_FEE",
		Payment: tinvest.MoneyValue{Currency: "rub", Units: "-301", Nano: -530000000},
	}
	got, err = ToEvent("acc", fee)
	if err != nil {
		t.Fatalf("fee: unexpected error: %v", err)
	}
	if got.Amount.Amount.String() != "-301.53" || !got.Quantity.IsZero() {
		t.Fatalf("fee: got amount %s, quantity %s", got.Amount.Amount, got.Quantity)
	}
}

func TestToEventEmptyPayment(t *testing.T) {
	op := tinvest.Operation{State: stateExecuted, Type: "OPERATION_TYPE_INPUT"}
	_, err := ToEvent("acc", op)
	if !errors.Is(err, ErrNoValue) {
		t.Fatalf("want ErrNoValue for empty payment, got %v", err)
	}
}

func TestToEvents(t *testing.T) {
	ops := []tinvest.Operation{
		{State: stateExecuted, Type: "OPERATION_TYPE_INPUT", ID: "1", Payment: rubValue("1000")},
		{State: "OPERATION_STATE_CANCELED", Type: "OPERATION_TYPE_BUY", ID: "2", Payment: rubValue("-500")},
		{State: stateExecuted, Type: "OPERATION_TYPE_COUPON", ID: "3", Payment: rubValue("50")},
	}

	events, err := ToEvents("acc", ops)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 || events[0].OperationID != "1" || events[1].OperationID != "3" {
		t.Fatalf("got %+v, want events 1 and 3", events)
	}
}

func TestToEventsStopsOnError(t *testing.T) {
	ops := []tinvest.Operation{
		{State: stateExecuted, Type: "OPERATION_TYPE_INPUT", ID: "1", Payment: rubValue("1000")},
		{State: stateExecuted, Type: "OPERATION_TYPE_SOMETHING_NEW", ID: "2", Payment: rubValue("1")},
	}

	events, err := ToEvents("acc", ops)
	if !errors.Is(err, ErrUnknownOperationType) {
		t.Fatalf("want ErrUnknownOperationType, got %v", err)
	}
	if events != nil {
		t.Fatalf("want nil events on error, got %d", len(events))
	}
}

func opFromJSON(t *testing.T, s string) tinvest.Operation {
	t.Helper()
	var op tinvest.Operation
	if err := json.Unmarshal([]byte(s), &op); err != nil {
		t.Fatal(err)
	}
	return op
}

func TestToEventsSplitsByContracts(t *testing.T) {
	type want struct {
		id     string
		uid    string
		amount string
	}
	tests := []struct {
		name string
		op   string
		want []want
	}{
		{
			name: "one contract",
			op: `{"id":"18127975","type":"OPERATION_TYPE_ACCRUING_VARMARGIN","state":"OPERATION_STATE_EXECUTED",
				"date":"2026-08-14T21:00:21Z","instrumentKind":"INSTRUMENT_TYPE_UNSPECIFIED",
				"payment":{"currency":"rub","units":"2885","nano":0},
				"childOperations":[{"instrumentUid":"574d37d8","payment":{"currency":"rub","units":"2885","nano":0}}]}`,
			want: []want{{"18127975:0", "574d37d8", "2885"}},
		},
		{
			name: "two contracts",
			op: `{"id":"m2","type":"OPERATION_TYPE_ACCRUING_VARMARGIN","state":"OPERATION_STATE_EXECUTED",
				"date":"2026-08-14T21:00:21Z","instrumentKind":"INSTRUMENT_TYPE_UNSPECIFIED",
				"payment":{"currency":"rub","units":"700","nano":0},
				"childOperations":[
					{"instrumentUid":"si-uid","payment":{"currency":"rub","units":"1000","nano":0}},
					{"instrumentUid":"br-uid","payment":{"currency":"rub","units":"-300","nano":0}}]}`,
			want: []want{{"m2:0", "si-uid", "1000"}, {"m2:1", "br-uid", "-300"}},
		},
		{
			name: "children do not add up",
			op: `{"id":"m3","type":"OPERATION_TYPE_ACCRUING_VARMARGIN","state":"OPERATION_STATE_EXECUTED",
				"date":"2026-08-14T21:00:21Z","instrumentKind":"INSTRUMENT_TYPE_UNSPECIFIED",
				"payment":{"currency":"rub","units":"700","nano":0},
				"childOperations":[
					{"instrumentUid":"si-uid","payment":{"currency":"rub","units":"1000","nano":0}},
					{"instrumentUid":"br-uid","payment":{"currency":"rub","units":"-200","nano":0}}]}`,
			want: []want{{"m3", "", "700"}},
		},
		{
			name: "option expiration without children",
			op: `{"id":"exp1","type":"OPERATION_TYPE_OPTION_EXPIRATION","state":"OPERATION_STATE_EXECUTED",
				"date":"2024-07-31T21:00:00Z","instrumentUid":"2b4ab15b","instrumentKind":"INSTRUMENT_TYPE_OPTION",
				"payment":{"currency":"rub","units":"264","nano":0},"childOperations":[]}`,
			want: []want{{"exp1", "2b4ab15b", "264"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToEvents("acc", []tinvest.Operation{opFromJSON(t, tt.op)})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d events, want %d", len(got), len(tt.want))
			}
			for i, w := range tt.want {
				e := got[i]
				if e.OperationID != w.id || e.InstrumentUID != w.uid || !e.Amount.Amount.Equal(decimal.RequireFromString(w.amount)) {
					t.Errorf("event %d = {%s %s %s}, want {%s %s %s}",
						i, e.OperationID, e.InstrumentUID, e.Amount.Amount, w.id, w.uid, w.amount)
				}
			}
		})
	}
}

// Вармаржа и экспирация опционов, отражённые с 00:00 по 00:30 МСК, — результат прошлого торгового дня
// (клиринговая сессия 23:50–00:30): дата — вчера, 23:59:59 МСК. Остальное — по своему времени.
// Времена — с Брокерского счёта: +5 130 в 00:00 02.06.2026, ночная комиссия в 00:42, экспирации в 18:50.
func TestToEventVarMarginDay(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	at := func(day, h, m, sec int) time.Time { return time.Date(2026, time.June, day, h, m, sec, 0, msk) }
	yesterday := at(1, 23, 59, 59)
	tests := []struct {
		name string
		typ  string
		date time.Time
		want time.Time
	}{
		{"вармаржа в 00:00:05", "OPERATION_TYPE_ACCRUING_VARMARGIN", at(2, 0, 0, 5), yesterday},
		{"списание вармаржи в 00:30:00", "OPERATION_TYPE_WRITING_OFF_VARMARGIN", at(2, 0, 30, 0), yesterday},
		{"вармаржа в 00:30:01", "OPERATION_TYPE_ACCRUING_VARMARGIN", at(2, 0, 30, 1), at(2, 0, 30, 1)},
		{"вармаржа в 23:59", "OPERATION_TYPE_ACCRUING_VARMARGIN", at(1, 23, 59, 48), at(1, 23, 59, 48)},
		{"вармаржа днём в 19:05 (до 2026 года)", "OPERATION_TYPE_ACCRUING_VARMARGIN", at(2, 19, 5, 0), at(2, 19, 5, 0)},
		{"комиссия в 00:10", "OPERATION_TYPE_MARGIN_FEE", at(2, 0, 10, 0), at(2, 0, 10, 0)},
		{"экспирация в 00:10", "OPERATION_TYPE_OPTION_EXPIRATION", at(2, 0, 10, 0), yesterday},
		{"экспирация в 18:50", "OPERATION_TYPE_OPTION_EXPIRATION", at(2, 18, 50, 5), at(2, 18, 50, 5)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			op := tinvest.Operation{State: stateExecuted, Type: tt.typ, ID: "1", Date: tt.date.UTC(), Payment: rubValue("5130")}
			got, err := ToEvent("acc", op)
			if err != nil {
				t.Fatal(err)
			}
			if !got.Date.Equal(tt.want) || got.Date.Location() != time.UTC {
				t.Errorf("date = %s, want %s", got.Date.In(msk), tt.want)
			}
		})
	}
}
