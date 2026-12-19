package store

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fillBroker кладёт в каждую брокерскую таблицу по строке; mark отличает строки разных баз.
func fillBroker(t *testing.T, s *Store, mark string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO accounts VALUES (?, '{}')`,
		`INSERT INTO operations VALUES ('acc', ?, 1, '{}')`,
		`INSERT INTO portfolios VALUES (?, '{}', 1)`,
		`INSERT INTO instruments VALUES (?, 'share', '{}', 1, 0)`,
		`INSERT INTO candles VALUES (?, '2026-12-01', '{}')`,
		`INSERT INTO sync_state VALUES ('candles', ?, '2026-12-01')`,
		`INSERT INTO accrued VALUES (?, '2026-12-01', '{}')`,
		`INSERT INTO logos VALUES (?, x'00', 1, 0)`,
		`INSERT INTO exchange VALUES (?, 'share', '{}', 1)`,
		`INSERT INTO bonds VALUES (?, '{}', 1, 0)`,
	} {
		if _, err := s.conn.ExecContext(ctx, q, mark); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// markColumn — в какой столбец таблицы fillBroker кладёт метку; у targets — счёт.
var markColumn = map[string]string{
	"accounts": "id", "operations": "id", "portfolios": "account_id", "instruments": "uid", "candles": "uid",
	"sync_state": "key", "accrued": "uid", "logos": "name", "exchange": "uid", "bonds": "uid", "targets": "account_id",
}

// tables — таблицы базы: имя → значения столбца markColumn по порядку; таблицы без него — nil.
func tables(t *testing.T, s *Store) map[string][]string {
	t.Helper()
	ctx := context.Background()
	var names []string
	rows, err := s.conn.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	rows.Close()

	result := make(map[string][]string)
	for _, name := range names {
		col, ok := markColumn[name]
		if !ok {
			result[name] = nil
			continue
		}
		var values []string
		rows, err := s.conn.QueryContext(ctx, "SELECT "+col+" FROM "+name+" ORDER BY 1")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			values = append(values, v)
		}
		rows.Close()
		result[name] = values
	}
	return result
}

func TestReplaceFromTemp(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	fillBroker(t, s, "old")
	if err := s.SaveTargets(ctx, "acc", []Target{{Key: "sber", UID: "sber-rub", Weight: "100"}}); err != nil {
		t.Fatal(err)
	}

	tmp, err := s.OpenTemp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fillBroker(t, tmp, "new")
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceFromTemp(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTemp(); err != nil {
		t.Fatal(err)
	}

	got := tables(t, s)
	for name, rows := range got {
		switch {
		case name == "targets":
			if !slices.Equal(rows, []string{"acc"}) {
				t.Errorf("targets: %v, want цель на месте", rows)
			}
		case !slices.Contains(brokerTables, name):
			// новая таблица: решить, брокерская она или данные человека.
			t.Errorf("таблица %s не разобрана в brokerTables", name)
		case !slices.Equal(rows, []string{"new"}):
			t.Errorf("%s: %v, want только строка временной базы", name, rows)
		}
	}
	if len(got) != len(brokerTables)+1 {
		t.Errorf("таблиц %d, want %d", len(got), len(brokerTables)+1)
	}
	if _, err := os.Stat(tempPath(s.path)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("временная база осталась: %v", err)
	}
}

// Перекачку прервали (закрыли программу): временная база осталась рядом с рабочей. Open её не трогает,
// RemoveTemp удаляет вместе с журналом; сама рабочая не тронута.
func TestRemoveTemp(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	path := filepath.Join(t.TempDir(), "fireball.db")
	s, err := Open(ctx, path, logger)
	if err != nil {
		t.Fatal(err)
	}
	fillBroker(t, s, "old")
	tmp, err := s.OpenTemp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fillBroker(t, tmp, "new")
	tmp.Close()
	s.Close()
	if err := os.WriteFile(tempPath(path)+"-wal", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err = Open(ctx, path, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(tempPath(path)); err != nil {
		t.Errorf("Open удалил временную базу: %v", err)
	}
	if err := RemoveTemp(path, logger); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{tempPath(path), tempPath(path) + "-wal", tempPath(path) + "-shm"} {
		if _, err := os.Stat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s остался: %v", filepath.Base(name), err)
		}
	}
	if got := tables(t, s)["accounts"]; !slices.Equal(got, []string{"old"}) {
		t.Errorf("accounts: %v, want прежние", got)
	}
	// второй раз удалять нечего — не ошибка.
	if err := RemoveTemp(path, logger); err != nil {
		t.Errorf("повторный RemoveTemp: %v", err)
	}
}

func TestReplaceFromTempRestoreOnCommitError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openTest(t)
	fillBroker(t, s, "old")
	tmp, err := s.OpenTemp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fillBroker(t, tmp, "new")
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	restored := 0
	err = s.ReplaceFromTempForToken(ctx, func() (func() error, error) {
		cancel() // после записи во внешнее хранилище, до COMMIT
		return func() error { restored++; return nil }, nil
	})
	if err == nil || restored != 1 {
		t.Fatalf("COMMIT: %v, восстановлений %d, want ошибка и 1", err, restored)
	}
	for name, rows := range tables(t, s) {
		if name != "targets" && !slices.Equal(rows, []string{"old"}) {
			t.Errorf("%s: %v, want прежние данные", name, rows)
		}
	}
}

func TestTokenChangePendingAfterRestoreFailure(t *testing.T) {
	s := openTest(t)
	fillBroker(t, s, "old")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tmp, err := s.OpenTemp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fillBroker(t, tmp, "new")
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("keychain locked")
	err = s.ReplaceFromTempForToken(ctx, func() (func() error, error) {
		cancel()
		return func() error { return failure }, nil
	})
	if !errors.Is(err, failure) {
		t.Fatalf("restore error lost: %v", err)
	}
	if got := tables(t, s)["accounts"]; !slices.Equal(got, []string{"old"}) {
		t.Fatalf("accounts after rollback: %v", got)
	}
	// Новое подключение видит незавершённую смену даже после отката SQLite.
	reopened, err := Open(context.Background(), s.path, s.logger)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if pending, err := reopened.TokenChangePending(context.Background()); err != nil || !pending {
		t.Fatalf("missing marker: %v", err)
	}
	if err := reopened.ReplaceFromTemp(context.Background()); err == nil {
		t.Fatal("перекачка без проверки токена сняла защиту")
	}
	if err := reopened.ConfirmToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pending, err := reopened.TokenChangePending(context.Background()); err != nil || pending {
		t.Fatalf("marker remains: %v", err)
	}
}
