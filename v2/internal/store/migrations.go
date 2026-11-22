package store

import (
	"context"
	"fmt"
)

// migrations — шаги схемы по порядку: после шага i версия схемы = i+1.
// Выпущенный шаг не меняется никогда: изменения — только новым шагом в конце.
var migrations = []string{
	`CREATE TABLE accounts (
		id  TEXT PRIMARY KEY,
		raw TEXT NOT NULL
	) STRICT`,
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
