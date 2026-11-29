package store

import (
	"context"
	"fmt"
)

// Target — цель Пропорций на счёте: бумага (ключ позиции), выбранный инструмент uid, доля в процентах
// строкой, как ввёл человек, и место в списке. Одна цель на бумагу.
type Target struct {
	AccountID string
	Key       string
	UID       string
	Weight    string
	Position  int
}

// SaveTargets заменяет цели счёта accountID целиком одной транзакцией; Position — порядок в targets.
func (s *Store) SaveTargets(ctx context.Context, accountID string, targets []Target) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save targets: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "DELETE FROM targets WHERE account_id = ?", accountID); err != nil {
		return fmt.Errorf("clear targets %s: %w", accountID, err)
	}

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO targets (account_id, key, uid, weight, position) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		return fmt.Errorf("prepare save targets: %w", err)
	}
	defer stmt.Close()

	for i, t := range targets {
		if _, err := stmt.ExecContext(ctx, accountID, t.Key, t.UID, t.Weight, i); err != nil {
			return fmt.Errorf("save target %s: %w", t.Key, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save targets: %w", err)
	}
	return nil
}

// Targets возвращает цели всех счетов: по счёту, внутри счёта — по месту в списке.
func (s *Store) Targets(ctx context.Context) ([]Target, error) {
	rows, err := s.conn.QueryContext(ctx,
		"SELECT account_id, key, uid, weight, position FROM targets ORDER BY account_id, position")
	if err != nil {
		return nil, fmt.Errorf("query targets: %w", err)
	}
	defer rows.Close()

	var targets []Target
	for rows.Next() {
		var t Target
		if err := rows.Scan(&t.AccountID, &t.Key, &t.UID, &t.Weight, &t.Position); err != nil {
			return nil, fmt.Errorf("scan target: %w", err)
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read targets: %w", err)
	}
	return targets, nil
}
