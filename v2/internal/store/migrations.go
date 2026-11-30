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
	`CREATE TABLE operations (
		account_id TEXT NOT NULL,
		id         TEXT NOT NULL,
		date       INTEGER NOT NULL,
		raw        TEXT NOT NULL,
		PRIMARY KEY (account_id, id)
	) STRICT`,
	`CREATE INDEX operations_account_date ON operations (account_id, date)`,
	`CREATE TABLE portfolios (
		account_id TEXT PRIMARY KEY,
		raw        TEXT NOT NULL,
		fetched_at INTEGER NOT NULL
	) STRICT`,
	`CREATE TABLE instruments (
		uid        TEXT PRIMARY KEY,
		kind       TEXT NOT NULL,
		raw        TEXT NOT NULL,
		fetched_at INTEGER NOT NULL,
		not_found  INTEGER NOT NULL
	) STRICT`,
	`CREATE TABLE candles (
		uid TEXT NOT NULL,
		day TEXT NOT NULL,
		raw TEXT NOT NULL,
		PRIMARY KEY (uid, day)
	) STRICT`,
	`CREATE TABLE sync_state (
		source    TEXT NOT NULL,
		key       TEXT NOT NULL,
		synced_to TEXT NOT NULL,
		PRIMARY KEY (source, key)
	) STRICT`,
	`CREATE TABLE accrued (
		uid TEXT NOT NULL,
		day TEXT NOT NULL,
		raw TEXT NOT NULL,
		PRIMARY KEY (uid, day)
	) STRICT`,
	`CREATE TABLE logos (
		name       TEXT PRIMARY KEY,
		image      BLOB,
		fetched_at INTEGER NOT NULL,
		not_found  INTEGER NOT NULL
	) STRICT`,
	`CREATE TABLE exchange (
		uid        TEXT PRIMARY KEY,
		kind       TEXT NOT NULL,
		raw        TEXT NOT NULL,
		fetched_at INTEGER NOT NULL
	) STRICT`,
	`CREATE TABLE targets (
		account_id TEXT NOT NULL,
		key        TEXT NOT NULL,
		uid        TEXT NOT NULL,
		weight     TEXT NOT NULL,
		position   INTEGER NOT NULL,
		PRIMARY KEY (account_id, key)
	) STRICT`,
	`CREATE TABLE bonds (
		uid        TEXT PRIMARY KEY,
		raw        TEXT NOT NULL,
		fetched_at INTEGER NOT NULL,
		not_found  INTEGER NOT NULL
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
