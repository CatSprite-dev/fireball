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

// Данные выдуманные: фьючерс на Сбербанк, 1 контракт = 100 акций, расчётная цена 320.
// Поставка — сделка с акцией на следующее утро после экспирации; комиссия — дочерняя операция,
// с полями той же акции, как у обычной сделки.
var deliveryDay = time.Date(2026, time.June, 20, 7, 0, 0, 0, time.UTC)

func shareOp(id, typ, payment, qty string, date time.Time) tinvest.Operation {
	return tinvest.Operation{
		ID: id, State: stateExecuted, Type: typ, Date: date, Payment: rubValue(payment), QuantityDone: qty,
		InstrumentUID: "sber-uid", AssetUID: "sber", InstrumentKind: "INSTRUMENT_TYPE_SHARE", InstrumentType: "share",
	}
}

// delivered — события счёта после поставки: деньги и акции на вечер дня до поставки и дня поставки.
type delivered struct {
	cashBefore, cashAfter decimal.Decimal
	flows                 *ledger.Flows
	qtyBefore             decimal.Decimal
}

func deliver(t *testing.T, ops []tinvest.Operation) delivered {
	t.Helper()
	events, err := ToEvents("acc", ops)
	if err != nil {
		t.Fatal(err)
	}
	for i := range events {
		events[i].BaseAmount = events[i].Amount
	}
	ledger.InheritInstruments(events)
	flows := ledger.ByInstrument(events, nil)
	cash := ledger.CashHistory(events, "RUB")
	before := deliveryDay.Add(-time.Hour)
	return delivered{
		cashBefore: cash.At(before), cashAfter: cash.At(deliveryDay.Add(time.Hour)),
		flows: flows["sber"], qtyBefore: flows["sber"].History.At(before),
	}
}

func TestDeliveryBuy(t *testing.T) {
	price := decimal.NewFromInt(320)
	got := deliver(t, []tinvest.Operation{
		{ID: "in", State: stateExecuted, Type: "OPERATION_TYPE_INPUT", Date: deliveryDay.AddDate(0, 0, -5), Payment: rubValue("50000")},
		shareOp("d", "OPERATION_TYPE_DELIVERY_BUY", "-32000", "100", deliveryDay),
		func() tinvest.Operation {
			fee := shareOp("fee", "OPERATION_TYPE_BROKER_FEE", "-16", "", deliveryDay.Add(time.Second))
			fee.ParentOperationID = "d"
			return fee
		}(),
	})
	f := got.flows
	if f == nil || f.Kind != ledger.InstrumentShare || !f.Quantity.Equal(decimal.NewFromInt(100)) {
		t.Fatalf("позиция акции: %+v", f)
	}
	// деньги −32 000 и комиссия −16; себестоимость 32 000, комиссия — на акции.
	if !got.cashAfter.Sub(got.cashBefore).Equal(decimal.NewFromInt(-32016)) {
		t.Errorf("деньги %s → %s, want −32 016", got.cashBefore, got.cashAfter)
	}
	if !f.Cost.Equal(decimal.NewFromInt(32000)) || !f.Fees.Equal(decimal.NewFromInt(-16)) {
		t.Errorf("себестоимость %s, комиссии %s; want 32000, −16", f.Cost, f.Fees)
	}
	// стоимость счёта (деньги + акции по 320) за день поставки меняется только на комиссию.
	before := got.cashBefore.Add(got.qtyBefore.Mul(price))
	after := got.cashAfter.Add(f.Quantity.Mul(price))
	if !after.Sub(before).Equal(decimal.NewFromInt(-16)) {
		t.Errorf("стоимость %s → %s, want −16", before, after)
	}
}

func TestDeliverySell(t *testing.T) {
	price := decimal.NewFromInt(320)
	got := deliver(t, []tinvest.Operation{
		shareOp("buy", "OPERATION_TYPE_BUY", "-30000", "100", deliveryDay.AddDate(0, 0, -5)),
		shareOp("d", "OPERATION_TYPE_DELIVERY_SELL", "32000", "100", deliveryDay),
		func() tinvest.Operation {
			fee := shareOp("fee", "OPERATION_TYPE_BROKER_FEE", "-16", "", deliveryDay.Add(time.Second))
			fee.ParentOperationID = "d"
			return fee
		}(),
	})
	f := got.flows
	if f == nil || !f.Quantity.IsZero() || !got.qtyBefore.Equal(decimal.NewFromInt(100)) {
		t.Fatalf("позиция акции: до %s, %+v", got.qtyBefore, f)
	}
	// деньги +32 000 − 16; зафиксировано 32 000 − 30 000 = 2 000, остатка нет.
	if !got.cashAfter.Sub(got.cashBefore).Equal(decimal.NewFromInt(31984)) {
		t.Errorf("деньги %s → %s, want +31 984", got.cashBefore, got.cashAfter)
	}
	if !f.Realized.Equal(decimal.NewFromInt(2000)) || !f.Cost.IsZero() || !f.Fees.Equal(decimal.NewFromInt(-16)) {
		t.Errorf("зафиксировано %s, себестоимость %s, комиссии %s; want 2000, 0, −16", f.Realized, f.Cost, f.Fees)
	}
	before := got.cashBefore.Add(got.qtyBefore.Mul(price))
	after := got.cashAfter.Add(f.Quantity.Mul(price))
	if !after.Sub(before).Equal(decimal.NewFromInt(-16)) {
		t.Errorf("стоимость %s → %s, want −16", before, after)
	}
}

// Поставка с фьючерсом или без инструмента — ошибка с id операции, а не сделка с обнулённой суммой.
func TestDeliveryWithoutUnderlying(t *testing.T) {
	futures := shareOp("d-fut", "OPERATION_TYPE_DELIVERY_BUY", "-32000", "100", deliveryDay)
	futures.InstrumentKind, futures.InstrumentType = "INSTRUMENT_TYPE_FUTURES", "futures"
	futuresType := shareOp("d-type", "OPERATION_TYPE_DELIVERY_SELL", "32000", "100", deliveryDay)
	futuresType.InstrumentType = "futures"
	empty := shareOp("d-empty", "OPERATION_TYPE_DELIVERY_BUY", "-32000", "100", deliveryDay)
	empty.InstrumentKind, empty.InstrumentType = "", ""
	emptyType := shareOp("d-notype", "OPERATION_TYPE_DELIVERY_BUY", "-32000", "100", deliveryDay)
	emptyType.InstrumentType = ""

	for _, op := range []tinvest.Operation{futures, futuresType, empty, emptyType} {
		_, err := ToEvent("acc", op)
		if !errors.Is(err, ErrDeliveryInstrument) {
			t.Errorf("%s: err = %v, want ErrDeliveryInstrument", op.ID, err)
			continue
		}
		if !strings.HasPrefix(err.Error(), "operation "+op.ID+":") {
			t.Errorf("%s: в ошибке нет id операции: %v", op.ID, err)
		}
	}
}
