package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/url"

	_ "modernc.org/sqlite"
)

// migrations — шаги схемы по порядку: после шага i версия схемы = i+1.
// Выпущенный шаг не меняется никогда: изменения — только новым шагом в конце.
var migrations = []string{}

type Store struct {
	conn   *sql.DB
	logger *slog.Logger
}

// Open открывает базу по пути path и доводит схему до последней версии.
func Open(ctx context.Context, path string, logger *slog.Logger) (*Store, error) {
	val := url.Values{}
	val.Add("_pragma", "journal_mode(WAL)")
	val.Add("_pragma", "busy_timeout(5000)")
	val.Add("_pragma", "foreign_keys(1)")

	conn, err := sql.Open("sqlite", path+"?"+val.Encode())
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	conn.SetMaxOpenConns(1)

	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{conn: conn, logger: logger}
	if err := s.migrate(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.conn.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("schema version %d is newer than this app knows (%d)", version, len(migrations))
	}
	if version == len(migrations) {
		return nil
	}

	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer tx.Rollback()

	for i := version; i < len(migrations); i++ {
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}

	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
		return fmt.Errorf("write schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration: %w", err)
	}

	s.logger.Info("schema migrated", "from", version, "to", len(migrations))
	return nil
}
