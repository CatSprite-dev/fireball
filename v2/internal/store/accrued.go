package store

import (
	"context"
	"fmt"
)

// Accrued — НКД и номинал облигации на один день: uid, день "2006-01-02" и сырой JSON как есть.
type Accrued struct {
	UID string
	Day string
	Raw []byte
}

// SaveAccrued записывает НКД одной транзакцией; запись того же инструмента и дня перезаписывается.
func (s *Store) SaveAccrued(ctx context.Context, accrued []Accrued) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save accrued: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO accrued (uid, day, raw) VALUES (?, ?, ?) ON CONFLICT(uid, day) DO UPDATE SET raw = excluded.raw")
	if err != nil {
		return fmt.Errorf("prepare save accrued: %w", err)
	}
	defer stmt.Close()

	for _, a := range accrued {
		if _, err := stmt.ExecContext(ctx, a.UID, a.Day, string(a.Raw)); err != nil {
			return fmt.Errorf("save accrued %s %s: %w", a.UID, a.Day, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save accrued: %w", err)
	}
	return nil
}

// Accrued возвращает НКД инструмента uid с дня from по день to включительно, по возрастанию дня.
func (s *Store) Accrued(ctx context.Context, uid, from, to string) ([]Accrued, error) {
	rows, err := s.conn.QueryContext(ctx,
		"SELECT uid, day, raw FROM accrued WHERE uid = ? AND day >= ? AND day <= ? ORDER BY day", uid, from, to)
	if err != nil {
		return nil, fmt.Errorf("query accrued %s: %w", uid, err)
	}
	defer rows.Close()

	var accrued []Accrued
	for rows.Next() {
		var a Accrued
		if err := rows.Scan(&a.UID, &a.Day, &a.Raw); err != nil {
			return nil, fmt.Errorf("scan accrued: %w", err)
		}
		accrued = append(accrued, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read accrued %s: %w", uid, err)
	}
	return accrued, nil
}

// LastAccruedDay возвращает последний сохранённый день НКД инструмента uid; false — данных нет.
func (s *Store) LastAccruedDay(ctx context.Context, uid string) (string, bool, error) {
	var day *string
	if err := s.conn.QueryRowContext(ctx, "SELECT MAX(day) FROM accrued WHERE uid = ?", uid).Scan(&day); err != nil {
		return "", false, fmt.Errorf("last accrued day %s: %w", uid, err)
	}
	if day == nil {
		return "", false, nil
	}
	return *day, true, nil
}
