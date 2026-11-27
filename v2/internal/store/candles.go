package store

import (
	"context"
	"fmt"
)

// Candle — дневная свеча инструмента: uid, день "2006-01-02" и сырой JSON как есть.
type Candle struct {
	UID string
	Day string
	Raw []byte
}

// SaveCandles записывает свечи одной транзакцией; свеча того же инструмента и дня перезаписывается.
func (s *Store) SaveCandles(ctx context.Context, candles []Candle) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save candles: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO candles (uid, day, raw) VALUES (?, ?, ?) ON CONFLICT(uid, day) DO UPDATE SET raw = excluded.raw")
	if err != nil {
		return fmt.Errorf("prepare save candles: %w", err)
	}
	defer stmt.Close()

	for _, c := range candles {
		if _, err := stmt.ExecContext(ctx, c.UID, c.Day, string(c.Raw)); err != nil {
			return fmt.Errorf("save candle %s %s: %w", c.UID, c.Day, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save candles: %w", err)
	}
	return nil
}

// Candles возвращает свечи инструмента uid с дня from по день to включительно, по возрастанию дня.
func (s *Store) Candles(ctx context.Context, uid, from, to string) ([]Candle, error) {
	rows, err := s.conn.QueryContext(ctx,
		"SELECT uid, day, raw FROM candles WHERE uid = ? AND day >= ? AND day <= ? ORDER BY day", uid, from, to)
	if err != nil {
		return nil, fmt.Errorf("query candles %s: %w", uid, err)
	}
	defer rows.Close()

	var candles []Candle
	for rows.Next() {
		var c Candle
		if err := rows.Scan(&c.UID, &c.Day, &c.Raw); err != nil {
			return nil, fmt.Errorf("scan candle: %w", err)
		}
		candles = append(candles, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read candles %s: %w", uid, err)
	}
	return candles, nil
}
