package store

import (
	"context"
	"fmt"
)

// Account — счёт брокера: ключ и сырой JSON как есть.
type Account struct {
	ID  string
	Raw []byte
}

// SaveAccounts записывает счета одной транзакцией; счёт с тем же ID перезаписывается.
func (s *Store) SaveAccounts(ctx context.Context, accounts []Account) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save accounts: %w", err)
	}
	defer tx.Rollback()

	for _, a := range accounts {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO accounts (id, raw) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET raw = excluded.raw",
			a.ID, string(a.Raw),
		); err != nil {
			return fmt.Errorf("save account %s: %w", a.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save accounts: %w", err)
	}
	return nil
}

// Accounts возвращает все сохранённые счета по возрастанию ID.
func (s *Store) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.conn.QueryContext(ctx, "SELECT id, raw FROM accounts ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("query accounts: %w", err)
	}
	defer rows.Close()

	var accounts []Account
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.Raw); err != nil {
			return nil, fmt.Errorf("scan account: %w", err)
		}
		accounts = append(accounts, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	return accounts, nil
}
