package ledger

import (
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/money"
	"github.com/shopspring/decimal"
)

// Овернайт — на уровне счёта: позиции бумаги нет, даже если в операции заполнен инструмент; деньги двигаются.
// Данные выдуманные: живых операций овернайта у автора нет.
func TestOvernightIsAccountLevel(t *testing.T) {
	day := time.Date(2026, time.March, 3, 18, 0, 0, 0, time.UTC)
	rub := func(s string) money.Money { return money.Money{Amount: decimal.RequireFromString(s), Currency: "RUB"} }
	overnight := func(id, uid, amount string, at time.Time) Event {
		return Event{OperationID: id, OperationKind: KindOvernight, InstrumentUID: uid, AssetUID: uid,
			InstrumentKind: InstrumentBond, Date: at, Amount: rub(amount), BaseAmount: rub(amount)}
	}
	events := []Event{
		overnight("place", "repo-uid", "-50000", day),
		overnight("back", "repo-uid", "50012.34", day.Add(14*time.Hour)),
		overnight("com", "", "-1.50", day.Add(14*time.Hour)),
	}

	if got := ByInstrument(events, nil); len(got) != 0 {
		t.Errorf("позиции: %v, want нет", got)
	}
	if got := PageKeys(events, nil); len(got) != 0 {
		t.Errorf("ключи позиций: %v, want нет", got)
	}
	cash := CashHistory(events, "RUB")
	if got := cash.At(day.Add(time.Hour)); !got.Equal(decimal.NewFromInt(-50000)) {
		t.Errorf("деньги после размещения %s, want −50000", got)
	}
	if got := cash.At(day.Add(15 * time.Hour)); !got.Equal(decimal.RequireFromString("10.84")) {
		t.Errorf("деньги после цикла %s, want 10.84", got)
	}
}
