package store

import (
	"context"
	"fmt"
	"time"
)

// Operation — операция брокера: счёт, ID, дата и сырой JSON как есть.
type Operation struct {
	AccountID string
	ID        string
	Date      time.Time
	Raw       []byte
}

// SaveOperations записывает операции одной транзакцией; операция с тем же счётом и ID перезаписывается.
func (s *Store) SaveOperations(ctx context.Context, ops []Operation) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save operations: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO operations (account_id, id, date, raw) VALUES (?, ?, ?, ?) "+
			"ON CONFLICT(account_id, id) DO UPDATE SET date = excluded.date, raw = excluded.raw")
	if err != nil {
		return fmt.Errorf("prepare save operations: %w", err)
	}
	defer stmt.Close()

	for _, op := range ops {
		if _, err := stmt.ExecContext(ctx, op.AccountID, op.ID, op.Date.UnixNano(), string(op.Raw)); err != nil {
			return fmt.Errorf("save operation %s/%s: %w", op.AccountID, op.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save operations: %w", err)
	}
	return nil
}

// ReplaceOperations заменяет все операции счёта accountID на ops одной транзакцией: каких нет в ops,
// те удаляются. Ошибка — в базе остаются прежние операции счёта.
func (s *Store) ReplaceOperations(ctx context.Context, accountID string, ops []Operation) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace operations %s: %w", accountID, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "DELETE FROM operations WHERE account_id = ?", accountID); err != nil {
		return fmt.Errorf("clear operations %s: %w", accountID, err)
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO operations (account_id, id, date, raw) VALUES (?, ?, ?, ?)")
	if err != nil {
		return fmt.Errorf("prepare replace operations %s: %w", accountID, err)
	}
	defer stmt.Close()

	for _, op := range ops {
		if op.AccountID != accountID {
			return fmt.Errorf("replace operations %s: operation %s belongs to %s", accountID, op.ID, op.AccountID)
		}
		if _, err := stmt.ExecContext(ctx, accountID, op.ID, op.Date.UnixNano(), string(op.Raw)); err != nil {
			return fmt.Errorf("save operation %s/%s: %w", accountID, op.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace operations %s: %w", accountID, err)
	}
	return nil
}

// Operations возвращает операции счёта accountID по возрастанию даты, при равной дате — по ID.
func (s *Store) Operations(ctx context.Context, accountID string) ([]Operation, error) {
	rows, err := s.conn.QueryContext(ctx,
		"SELECT account_id, id, date, raw FROM operations WHERE account_id = ? ORDER BY date, id", accountID)
	if err != nil {
		return nil, fmt.Errorf("query operations %s: %w", accountID, err)
	}
	defer rows.Close()

	var ops []Operation
	for rows.Next() {
		var op Operation
		var date int64
		if err := rows.Scan(&op.AccountID, &op.ID, &date, &op.Raw); err != nil {
			return nil, fmt.Errorf("scan operation: %w", err)
		}
		op.Date = time.Unix(0, date).UTC()
		ops = append(ops, op)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read operations %s: %w", accountID, err)
	}
	return ops, nil
}

// LastOperationDate возвращает дату последней сохранённой операции счёта; false — операций нет.
func (s *Store) LastOperationDate(ctx context.Context, accountID string) (time.Time, bool, error) {
	var date *int64
	if err := s.conn.QueryRowContext(ctx,
		"SELECT MAX(date) FROM operations WHERE account_id = ?", accountID).Scan(&date); err != nil {
		return time.Time{}, false, fmt.Errorf("last operation date %s: %w", accountID, err)
	}
	if date == nil {
		return time.Time{}, false, nil
	}
	return time.Unix(0, *date).UTC(), true, nil
}
