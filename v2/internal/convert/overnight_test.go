package convert

import (
	"testing"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Виды овернайта из документации брокера (Enums → OperationType): «Доход по сделке РЕПО овернайт»,
// «Размещение биржевого овернайта», «Списание комиссии», «Доход от оверанайта». Знак — как пришёл.
func TestToEventOvernight(t *testing.T) {
	for typ, payment := range map[string]string{
		"OPERATION_TYPE_OVERNIGHT":      "12",
		"OPERATION_TYPE_OVER_INCOME":    "12",
		"OPERATION_TYPE_OVER_COM":       "-1",
		"OPERATION_TYPE_OVER_PLACEMENT": "-50000",
	} {
		op := tinvest.Operation{ID: "o", State: stateExecuted, Type: typ, Date: transferDay, Payment: rubValue(payment)}
		got, err := ToEvent("acc", op)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if got.OperationKind != ledger.KindOvernight || got.Amount.Amount.String() != payment {
			t.Errorf("%s: %s %s, want overnight %s", typ, got.OperationKind, got.Amount.Amount, payment)
		}
	}
}
