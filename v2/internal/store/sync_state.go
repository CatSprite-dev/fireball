package store

import (
	"context"
	"fmt"
)

// SyncState — до какого дня "2006-01-02" включительно источник source скачан для ключа key.
// Исключение — источник sync, ключ last: там время последней удачной синхронизации в RFC 3339.
type SyncState struct {
	Source   string
	Key      string
	SyncedTo string
}

// SaveSyncStates записывает состояния одной транзакцией; состояние того же источника и ключа перезаписывается.
func (s *Store) SaveSyncStates(ctx context.Context, states []SyncState) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save sync state: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO sync_state (source, key, synced_to) VALUES (?, ?, ?) "+
			"ON CONFLICT(source, key) DO UPDATE SET synced_to = excluded.synced_to")
	if err != nil {
		return fmt.Errorf("prepare save sync state: %w", err)
	}
	defer stmt.Close()

	for _, st := range states {
		if _, err := stmt.ExecContext(ctx, st.Source, st.Key, st.SyncedTo); err != nil {
			return fmt.Errorf("save sync state %s %s: %w", st.Source, st.Key, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save sync state: %w", err)
	}
	return nil
}

// SyncStates возвращает состояния источника source по возрастанию ключа.
func (s *Store) SyncStates(ctx context.Context, source string) ([]SyncState, error) {
	rows, err := s.conn.QueryContext(ctx,
		"SELECT source, key, synced_to FROM sync_state WHERE source = ? ORDER BY key", source)
	if err != nil {
		return nil, fmt.Errorf("query sync state %s: %w", source, err)
	}
	defer rows.Close()

	var states []SyncState
	for rows.Next() {
		var st SyncState
		if err := rows.Scan(&st.Source, &st.Key, &st.SyncedTo); err != nil {
			return nil, fmt.Errorf("scan sync state: %w", err)
		}
		states = append(states, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read sync state %s: %w", source, err)
	}
	return states, nil
}
