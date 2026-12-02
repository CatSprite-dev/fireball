package convert

import (
	"testing"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// OPERATION_TYPE_OTHER — «Операция по счету» по документации брокера; знак — как пришёл.
func TestToEventOther(t *testing.T) {
	for _, payment := range []string{"250", "-70"} {
		op := tinvest.Operation{ID: "o", State: stateExecuted, Type: "OPERATION_TYPE_OTHER", Date: transferDay, Payment: rubValue(payment)}
		got, err := ToEvent("acc", op)
		if err != nil {
			t.Fatal(err)
		}
		if got.OperationKind != ledger.KindOther || got.Amount.Amount.String() != payment {
			t.Errorf("%s: %s %s, want other %s", payment, got.OperationKind, got.Amount.Amount, payment)
		}
	}
}
