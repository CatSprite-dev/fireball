package load

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Две операции, которые не посчитать, на двух счетах: перевод бумаг от другого брокера (вид, которого
// convert не знает) и передача дивиденда без бумаги. Read не останавливается на первой: в ошибке обе,
// с названием счёта, типом, названием у брокера, датой и причиной. Обычная операция между ними
// разбирается без ошибки и в список не попадает.
func TestReadUnsupported(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var accounts []store.Account
	var portfolios []store.Portfolio
	for _, a := range []tinvest.Account{
		{ID: "broker", Name: "Брокерский", Type: "ACCOUNT_TYPE_TINKOFF", Status: string(tinvest.AccountStatusOpen)},
		{ID: "iis", Name: "ИИС", Type: "ACCOUNT_TYPE_TINKOFF_IIS", Status: string(tinvest.AccountStatusOpen)},
	} {
		raw, _ := json.Marshal(a)
		accounts = append(accounts, store.Account{ID: a.ID, Raw: raw})
		portfolios = append(portfolios, store.Portfolio{AccountID: a.ID, Raw: []byte(`{}`)})
	}
	if err := st.SaveAccounts(ctx, accounts); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePortfolios(ctx, portfolios); err != nil {
		t.Fatal(err)
	}

	transferDate := time.Date(2025, time.March, 3, 9, 0, 0, 0, time.UTC)
	dividendDate := time.Date(2025, time.June, 10, 12, 0, 0, 0, time.UTC)
	operation := func(accountID string, op tinvest.Operation) store.Operation {
		op.State = "OPERATION_STATE_EXECUTED"
		raw, _ := json.Marshal(op)
		return store.Operation{AccountID: accountID, ID: op.ID, Date: op.Date, Raw: raw}
	}
	ops := []store.Operation{
		operation("broker", tinvest.Operation{
			ID: "1", Type: "OPERATION_TYPE_INPUT_SECURITIES", Description: "Зачисление ценных бумаг", Date: transferDate,
		}),
		operation("broker", tinvest.Operation{
			ID: "2", Type: "OPERATION_TYPE_INPUT", Description: "Пополнение счета", Date: transferDate.AddDate(0, 0, 1),
			Payment: tinvest.MoneyValue{Currency: "rub", Units: "1000"},
		}),
		operation("iis", tinvest.Operation{
			ID: "3", Type: "OPERATION_TYPE_DIVIDEND_TRANSFER", Date: dividendDate,
			Payment: tinvest.MoneyValue{Currency: "rub", Units: "50"},
		}),
	}
	if err := st.SaveOperations(ctx, ops); err != nil {
		t.Fatal(err)
	}

	_, err = New(st, "RUB", logger).Read(ctx)
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("err = %v, want *UnsupportedError", err)
	}
	want := []UnsupportedOperation{
		{Account: "Брокерский", Type: "OPERATION_TYPE_INPUT_SECURITIES", Name: "Зачисление ценных бумаг", Date: transferDate, Reason: ReasonUnknownType},
		{Account: "ИИС", Type: "OPERATION_TYPE_DIVIDEND_TRANSFER", Date: dividendDate, Reason: ReasonNoInstrument},
	}
	if len(unsupported.Operations) != len(want) {
		t.Fatalf("операций %d, want %d: %+v", len(unsupported.Operations), len(want), unsupported.Operations)
	}
	for i, w := range want {
		got := unsupported.Operations[i]
		if got.Account != w.Account || got.Type != w.Type || got.Name != w.Name || !got.Date.Equal(w.Date) || got.Reason != w.Reason {
			t.Errorf("%d: got %+v, want %+v", i, got, w)
		}
	}
}
