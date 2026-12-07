package store

import (
	"context"
	"fmt"
	"time"
)

// Portfolio — последний портфель счёта от брокера: сырой JSON и когда он получен.
type Portfolio struct {
	AccountID string
	Raw       []byte
	FetchedAt time.Time
}

// SavePortfolios записывает портфели одной транзакцией; портфель того же счёта перезаписывается.
func (s *Store) SavePortfolios(ctx context.Context, portfolios []Portfolio) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save portfolios: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO portfolios (account_id, raw, fetched_at) VALUES (?, ?, ?) "+
			"ON CONFLICT(account_id) DO UPDATE SET raw = excluded.raw, fetched_at = excluded.fetched_at")
	if err != nil {
		return fmt.Errorf("prepare save portfolios: %w", err)
	}
	defer stmt.Close()

	for _, p := range portfolios {
		if _, err := stmt.ExecContext(ctx, p.AccountID, string(p.Raw), p.FetchedAt.UnixNano()); err != nil {
			return fmt.Errorf("save portfolio %s: %w", p.AccountID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save portfolios: %w", err)
	}
	return nil
}

// Portfolios возвращает все сохранённые портфели по возрастанию ID счёта.
func (s *Store) Portfolios(ctx context.Context) ([]Portfolio, error) {
	rows, err := s.conn.QueryContext(ctx, "SELECT account_id, raw, fetched_at FROM portfolios ORDER BY account_id")
	if err != nil {
		return nil, fmt.Errorf("query portfolios: %w", err)
	}
	defer rows.Close()

	var portfolios []Portfolio
	for rows.Next() {
		var p Portfolio
		var fetched int64
		if err := rows.Scan(&p.AccountID, &p.Raw, &fetched); err != nil {
			return nil, fmt.Errorf("scan portfolio: %w", err)
		}
		p.FetchedAt = time.Unix(0, fetched).UTC()
		portfolios = append(portfolios, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read portfolios: %w", err)
	}
	return portfolios, nil
}
