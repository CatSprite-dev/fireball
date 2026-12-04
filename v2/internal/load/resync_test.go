package load

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// resyncBroker — брокер с одним счётом и одной операцией, справочники пустые: на пустой базе
// проходят все шаги Sync. failBonds — список облигаций отвечает ошибкой (сбой шага exchange).
func resyncBroker(failBonds bool) *fakeTransport {
	return &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		ok := func(body string) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
		}
		switch r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:] {
		case "GetAccounts":
			return ok(`{"accounts":[{"id":"new","type":"ACCOUNT_TYPE_TINKOFF","status":"ACCOUNT_STATUS_OPEN","openedDate":"2026-01-01T00:00:00Z"}]}`)
		case "GetOperationsByCursor":
			return ok(`{"hasNext":false,"items":[{"id":"new-op","date":"2026-02-01T10:00:00Z","type":"OPERATION_TYPE_INPUT","payment":{"currency":"rub","units":"1000"}}]}`)
		case "GetPortfolio":
			return ok(`{"accountId":"new","positions":[]}`)
		case "Bonds":
			if failBonds {
				return &http.Response{StatusCode: http.StatusInternalServerError, Header: http.Header{},
					Body: io.NopCloser(strings.NewReader(`{"code":13,"message":"internal error","description":"70001"}`))}, nil
			}
		}
		return ok(`{"instruments":[]}`)
	}}
}

func TestResync(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(dir, "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// рабочая база: прежний счёт с операцией и цель Пропорций.
	raw, _ := json.Marshal(tinvest.Account{ID: "old", Type: "ACCOUNT_TYPE_TINKOFF", Status: string(tinvest.AccountStatusOpen)})
	if err := st.SaveAccounts(ctx, []store.Account{{ID: "old", Raw: raw}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveOperations(ctx, []store.Operation{{AccountID: "old", ID: "old-op", Date: time.Date(2025, time.May, 1, 0, 0, 0, 0, time.UTC), Raw: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveTargets(ctx, "old", []store.Target{{Key: "sber", UID: "sber-rub", Weight: "100"}}); err != nil {
		t.Fatal(err)
	}

	l := New(st, "RUB", logger)
	l.UseToken("token")
	// что в рабочей базе: счета, операции счёта account, цели — и не осталось ли временной базы.
	check := func(name, account, op string) {
		t.Helper()
		accounts, err := st.Accounts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ops, err := st.Operations(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		targets, err := st.Targets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(accounts) != 1 || accounts[0].ID != account || len(ops) != 1 || ops[0].ID != op {
			t.Errorf("%s: счета %v, операции %v; want %s, %s", name, accounts, ops, account, op)
		}
		if len(targets) != 1 || targets[0].UID != "sber-rub" {
			t.Errorf("%s: цели %v, want на месте", name, targets)
		}
		files, _ := os.ReadDir(dir)
		if i := slices.IndexFunc(files, func(f os.DirEntry) bool { return strings.Contains(f.Name(), "resync") }); i >= 0 {
			t.Errorf("%s: временная база осталась: %s", name, files[i].Name())
		}
	}

	// сбой одного шага (справочник облигаций): счета прошли, но перекачка не удалась — рабочая база прежняя.
	useTransport(t, resyncBroker(true))
	if err := l.Resync(ctx, nil); err == nil || !strings.Contains(err.Error(), "sync exchange") {
		t.Fatalf("сбой шага: err = %v, want ошибку exchange", err)
	}
	check("сбой шага", "old", "old-op")

	// все шаги прошли: брокерские таблицы заменены скачанным, цели на месте, время синхронизации — новое.
	useTransport(t, resyncBroker(false))
	start := time.Now().Add(-time.Second)
	if err := l.Resync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	check("успех", "new", "new-op")
	if synced, err := l.readSyncedAt(ctx); err != nil || synced.Before(start) {
		t.Errorf("время синхронизации %v (%v), want после %v", synced, err, start)
	}
}

// useTransport подменяет сеть клиента tinvest до конца теста.
func useTransport(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	saved := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = saved })
}
