package load

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/money"
)

func TestCandleUIDsAndRequests(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	event := func(kind ledger.OperationKind, date time.Time, currency string) ledger.Event {
		return ledger.Event{
			AccountID:     "acc",
			OperationID:   date.Format(time.DateOnly),
			Date:          date.Add(9 * time.Hour),
			OperationKind: kind,
			Amount:        money.Money{Amount: decimal.NewFromInt(-100), Currency: currency},
		}
	}
	deposit := event(ledger.KindDeposit, day(time.March, 2), "RUB")
	deposit.Amount.Amount = decimal.NewFromInt(1000)
	buy := event(ledger.KindBuy, day(time.March, 5), "USD")
	buy.InstrumentUID, buy.AssetUID, buy.InstrumentKind, buy.Quantity = "a-old", "a", ledger.InstrumentShare, decimal.NewFromInt(1)
	more := event(ledger.KindBuy, day(time.April, 1), "RUB")
	more.InstrumentUID, more.AssetUID, more.InstrumentKind, more.Quantity = "a-new", "a", ledger.InstrumentShare, decimal.NewFromInt(1)
	events := []ledger.Event{deposit, buy, more}

	cur := convert.Currencies{Exchange: map[string]convert.CurrencyInstrument{
		"USD": {UID: "usd-tom", Nominal: decimal.NewFromInt(1)},
		"EUR": {UID: "eur-tom", Nominal: decimal.NewFromInt(1)},
	}}
	// бумагу «a» уже качали по 10 апреля, остальное — ни разу.
	syncedTo := map[string]time.Time{"a-new": day(time.April, 10)}

	b := &book{events: events, cur: cur, indexUIDs: map[string]string{"MCFTR": "mcftr"}}

	// первая операция 2 марта: новое качается с 2 марта минус historyLead дней; a-new — с 9 апреля.
	// EUR не нужна — её нет в событиях.
	first := ledger.FirstDay(b.events)
	if !first.Equal(day(time.March, 2)) {
		t.Fatalf("FirstDay = %s, want 2026-03-02", first.Format(time.DateOnly))
	}
	got := candleRequests(b.candleUIDs("RUB"), first.AddDate(0, 0, -historyLead), syncedTo)

	start := day(time.January, 16)
	want := []candleRequest{
		{UID: "a-new", From: day(time.April, 9)},
		{UID: "a-old", From: start},
		{UID: "mcftr", From: start},
		{UID: "usd-tom", From: start},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].UID != want[i].UID || !got[i].From.Equal(want[i].From) {
			t.Errorf("#%d: got %s %s, want %s %s", i, got[i].UID, got[i].From.Format(time.DateOnly), want[i].UID, want[i].From.Format(time.DateOnly))
		}
	}

	if got := ledger.FirstDay(nil); !got.IsZero() {
		t.Errorf("без операций: FirstDay = %s, want zero", got)
	}
}
