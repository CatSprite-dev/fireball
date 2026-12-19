package load

import (
	"context"
	"encoding/json"
	"errors"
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
	useTransport(l, resyncBroker(true))
	if err := l.Resync(ctx, nil); err == nil || !strings.Contains(err.Error(), "sync exchange") {
		t.Fatalf("сбой шага: err = %v, want ошибку exchange", err)
	}
	check("сбой шага", "old", "old-op")

	// все шаги прошли: брокерские таблицы заменены скачанным, цели на месте, время синхронизации — новое.
	useTransport(l, resyncBroker(false))
	start := time.Now().Add(-time.Second)
	if err := l.Resync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	check("успех", "new", "new-op")
	if synced, err := l.readSyncedAt(ctx); err != nil || synced.Before(start) {
		t.Errorf("время синхронизации %v (%v), want после %v", synced, err, start)
	}
}

// useTransport подставляет брокера: клиент с токеном ходит через transport.
func useTransport(l *Loader, transport http.RoundTripper) {
	l.transport = transport
	l.UseToken("token")
}

// После прерывания между сохранением токена и COMMIT новый токен может встретить старую базу.
func TestSyncDoesNotMixAccounts(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveAccounts(ctx, []store.Account{{ID: "old", Raw: []byte(`{"id":"old"}`)}}); err != nil {
		t.Fatal(err)
	}
	l := New(st, "RUB", logger)
	useTransport(l, resyncBroker(false))
	var steps []string
	_, err = l.Sync(ctx, func(step string) { steps = append(steps, step) })
	accounts, readErr := st.Accounts(ctx)
	if err == nil || !slices.Equal(steps, []string{StepAccounts}) || readErr != nil || len(accounts) != 1 || accounts[0].ID != "old" {
		t.Fatalf("Sync: %v, шаги %v, счета %v (%v), want только шаг счетов с ошибкой и прежний счёт", err, steps, accounts, readErr)
	}
}

func TestConnectReplaceAccounts(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, id := range []string{"old", "new"} {
		raw, _ := json.Marshal(tinvest.Account{ID: id, Type: "ACCOUNT_TYPE_TINKOFF"})
		if err := st.SaveAccounts(ctx, []store.Account{{ID: id, Raw: raw}}); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveTargets(ctx, id, []store.Target{{Key: "stock", UID: "uid", Weight: "100"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveOperations(ctx, []store.Operation{{AccountID: "old", ID: "old-op", Raw: []byte("{}")}}); err != nil {
		t.Fatal(err)
	}
	l := New(st, "RUB", logger)
	useTransport(l, resyncBroker(false))
	previous := l.api()
	saved := 0
	var saveErr error
	save := func() (func() error, error) {
		saved++
		return nil, saveErr
	}
	checkOld := func() {
		t.Helper()
		accounts, err := st.Accounts(ctx)
		if err != nil || len(accounts) != 2 || l.api() != previous {
			t.Fatalf("прежние счета или клиент потеряны: %v", err)
		}
		targets, err := st.Targets(ctx)
		if err != nil || len(targets) != 2 {
			t.Fatalf("прежние цели потеряны: %v", err)
		}
		ops, err := st.Operations(ctx, "old")
		if err != nil || len(ops) != 1 || ops[0].ID != "old-op" {
			t.Fatalf("прежняя операция потеряна: %v", err)
		}
	}
	code, err := l.Connect(ctx, "next", "", save)
	if code == "" || err != nil || saved != 0 {
		t.Fatalf("ожидалось подтверждение без сохранения: %v, записей %d", err, saved)
	}
	checkOld()
	if retry, err := l.Connect(ctx, "next", "outdated", save); retry != code || err != nil || saved != 0 {
		t.Fatalf("неверное подтверждение принято: %v", err)
	}
	l.transport = resyncBroker(true)
	if _, err := l.Connect(ctx, "next", code, save); err == nil || !strings.Contains(err.Error(), "sync exchange") || saved != 0 {
		t.Fatalf("сбой перекачки: %v, записей %d", err, saved)
	}
	checkOld()
	l.transport = resyncBroker(false)
	saveErr = errors.New("keychain unavailable")
	if _, err := l.Connect(ctx, "next", code, save); !errors.Is(err, saveErr) || saved != 1 {
		t.Fatalf("сбой сохранения: %v, записей %d", err, saved)
	}
	checkOld()
	saveErr = nil
	if retry, err := l.Connect(ctx, "next", code, save); err != nil || retry != "" || saved != 2 || l.api() == previous {
		t.Fatalf("смена токена: %v, записей %d", err, saved)
	}
	accounts, err := st.Accounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].ID != "new" {
		t.Fatalf("ожидался только новый счёт: %v", err)
	}
	targets, err := st.Targets(ctx)
	if err != nil || len(targets) != 1 || targets[0].AccountID != "new" || targets[0].Weight != "100" {
		t.Fatalf("цели оставшегося счёта: %v, %v", targets, err)
	}
	if ops, err := st.Operations(ctx, "old"); err != nil || len(ops) != 0 {
		t.Fatalf("остались старые операции: %v, %v", ops, err)
	}
	if ops, err := st.Operations(ctx, "new"); err != nil || len(ops) != 1 || ops[0].ID != "new-op" {
		t.Fatalf("не загрузились новые операции: %v, %v", ops, err)
	}
	// На том же наборе смена не требует перекачки. Сбой сохранения оставляет прежнего клиента.
	previous = l.api()
	l.transport = resyncBroker(true)
	saveErr = errors.New("cannot save")
	if _, err := l.Connect(ctx, "again", "", save); !errors.Is(err, saveErr) || l.api() != previous {
		t.Fatalf("сбой записи на тех же счетах: %v", err)
	}
	saveErr = nil
	if retry, err := l.Connect(ctx, "again", "", save); err != nil || retry != "" || saved != 4 || l.api() == previous {
		t.Fatalf("перевыпуск токена: %v, записей %d", err, saved)
	}
}
