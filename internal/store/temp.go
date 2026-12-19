package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
)

// brokerTables — таблицы с данными брокера и состоянием их докачки: их ReplaceFromTemp берёт из
// временной базы. targets — данные человека, версия схемы — PRAGMA user_version: их она не трогает.
var brokerTables = []string{
	"accounts", "operations", "portfolios", "instruments", "candles",
	"accrued", "logos", "exchange", "bonds", "sync_state",
}

// tempPath — временная база рядом с рабочей path: одно фиксированное имя.
func tempPath(path string) string { return path + ".resync" }

// RemoveTemp удаляет временную базу рядом с базой path вместе с её журналом WAL, если она есть:
// например, оставшуюся от перекачки, которую прервали закрытием программы.
func RemoveTemp(path string, logger *slog.Logger) error {
	removed := false
	for _, name := range []string{tempPath(path), tempPath(path) + "-wal", tempPath(path) + "-shm"} {
		err := os.Remove(name)
		switch {
		case err == nil:
			removed = true
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("remove temp db: %w", err)
		}
	}
	if removed {
		logger.Info("temp db removed")
	}
	return nil
}

// OpenTemp открывает пустую временную базу рядом с рабочей, с той же схемой: в неё скачивается всё
// заново, рабочая база тем временем не меняется. Оставшаяся от прошлого раза удаляется.
// После скачки — Close, ReplaceFromTemp при успехе, RemoveTemp в любом случае.
func (s *Store) OpenTemp(ctx context.Context) (*Store, error) {
	if err := s.RemoveTemp(); err != nil {
		return nil, err
	}
	return Open(ctx, tempPath(s.path), s.logger)
}

// RemoveTemp удаляет временную базу рядом с этой (RemoveTemp); её Store должен быть уже закрыт.
func (s *Store) RemoveTemp() error { return RemoveTemp(s.path, s.logger) }

// ReplaceFromTemp одной транзакцией заменяет брокерские таблицы рабочей базы содержимым временной
// (OpenTemp, уже закрытой). Цели Пропорций не трогаются. Ошибка — в рабочей базе всё прежнее.
func (s *Store) ReplaceFromTemp(ctx context.Context) error {
	return s.ReplaceFromTempForToken(ctx, nil)
}

// TokenChangePending — процесс мог завершиться между записью токена и COMMIT.
// До повторной проверки счетов доверять сохранённому токену нельзя.
func (s *Store) TokenChangePending(ctx context.Context) (bool, error) {
	var pending bool
	err := s.conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sync_state WHERE source='token' AND key='pending')").Scan(&pending)
	return pending, err
}

const clearTokenChange = "DELETE FROM sync_state WHERE source='token' AND key='pending'"

// ConfirmToken снимает метку при повторном вводе токена с прежними счетами.
func (s *Store) ConfirmToken(ctx context.Context) error {
	_, err := s.conn.ExecContext(ctx, clearTokenChange)
	return err
}

// ReplaceFromTempForToken при смене набора счетов удаляет и цели исчезнувших счетов.
// Внешнее хранилище меняем последним, когда вся работа с таблицами уже прошла.
// Если COMMIT не удался, компенсируем запись вне SQLite.
func (s *Store) ReplaceFromTempForToken(ctx context.Context, save func() (restore func() error, err error)) error {
	if save == nil {
		// Обычная перекачка не подтверждает, что запись Keychain восстановлена.
		pending, err := s.TokenChangePending(ctx)
		if err != nil {
			return err
		}
		if pending {
			return errors.New("повторно введите токен перед полной загрузкой")
		}
	}
	conn, err := s.conn.Conn(ctx)
	if err != nil {
		return fmt.Errorf("replace from temp db: %w", err)
	}
	defer conn.Close()

	// ATTACH внутри транзакции нельзя: сначала подключить, после — отключить.
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS temp_db", tempPath(s.path)); err != nil {
		return fmt.Errorf("attach temp db: %w", err)
	}
	defer conn.ExecContext(context.Background(), "DETACH DATABASE temp_db")

	// Отдельная запись переживёт незавершённую транзакцию. При успехе
	// она исчезнет вместе со старым sync_state в самой транзакции.
	var undoMarker bool
	if save != nil {
		result, err := conn.ExecContext(ctx, "INSERT OR IGNORE INTO sync_state VALUES ('token', 'pending', '1')")
		if err != nil {
			return err
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return err
		}
		undoMarker = inserted != 0
		defer func() {
			if undoMarker {
				if _, err := conn.ExecContext(context.Background(), clearTokenChange); err != nil {
					s.logger.Warn("token confirmation required on restart", "error", err)
				}
			}
		}()
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace from temp db: %w", err)
	}
	defer tx.Rollback()

	for _, table := range brokerTables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM main."+table); err != nil {
			return fmt.Errorf("clear %s: %w", table, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO main."+table+" SELECT * FROM temp_db."+table); err != nil {
			return fmt.Errorf("copy %s: %w", table, err)
		}
	}

	var restore func() error
	if save != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM main.targets WHERE account_id NOT IN (SELECT id FROM main.accounts)"); err != nil {
			return fmt.Errorf("prune targets: %w", err)
		}
		restore, err = save()
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		if restore != nil {
			if restoreErr := restore(); restoreErr != nil {
				undoMarker = false
				err = errors.Join(err, fmt.Errorf("не удалось восстановить прежний токен: %w", restoreErr))
			}
		}
		return fmt.Errorf("commit replace from temp db: %w", err)
	}
	undoMarker = false
	return nil
}
