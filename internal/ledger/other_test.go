package ledger

import (
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/shopspring/decimal"
)

// «Операция по счёту» — на уровне счёта: позиции бумаги нет, даже если инструмент заполнен; деньги двигаются.
// Данные выдуманные: живых операций OTHER у автора нет.
func TestOtherIsAccountLevel(t *testing.T) {
	day := time.Date(2026, time.March, 3, 9, 0, 0, 0, time.UTC)
	rub := func(s string) money.Money { return money.Money{Amount: decimal.RequireFromString(s), Currency: "RUB"} }
	events := []Event{
		{OperationID: "o1", OperationKind: KindOther, InstrumentUID: "a-uid", AssetUID: "a", InstrumentKind: InstrumentShare,
			Date: day, Amount: rub("250"), BaseAmount: rub("250")},
		{OperationID: "o2", OperationKind: KindOther, Date: day.Add(time.Hour), Amount: rub("-70.5"), BaseAmount: rub("-70.5")},
	}

	if got := ByInstrument(events, nil); len(got) != 0 {
		t.Errorf("позиции: %v, want нет", got)
	}
	if got := PageKeys(events, nil); len(got) != 0 {
		t.Errorf("ключи позиций: %v, want нет", got)
	}
	if got := CashHistory(events, "RUB").At(day.Add(2 * time.Hour)); !got.Equal(decimal.RequireFromString("179.5")) {
		t.Errorf("деньги %s, want 179.5", got)
	}
}
