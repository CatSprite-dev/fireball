package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ExchangeItem — бумага из справочника биржи: uid, вид (share, bond, etf), сырой JSON и когда получена.
// Отдельно от instruments: там карточки из операций, и одинаковый uid перезаписал бы вид.
type ExchangeItem struct {
	UID       string
	Kind      string
	Raw       []byte
	FetchedAt time.Time
}

// ReplaceExchange заменяет все бумаги вида kind одной транзакцией: каких нет в items, те удаляются.
// Бумаги других видов не трогаются.
func (s *Store) ReplaceExchange(ctx context.Context, kind string, items []ExchangeItem) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace exchange %s: %w", kind, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "DELETE FROM exchange WHERE kind = ?", kind); err != nil {
		return fmt.Errorf("clear exchange %s: %w", kind, err)
	}

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO exchange (uid, kind, raw, fetched_at) VALUES (?, ?, ?, ?) "+
			"ON CONFLICT(uid) DO UPDATE SET kind = excluded.kind, raw = excluded.raw, fetched_at = excluded.fetched_at")
	if err != nil {
		return fmt.Errorf("prepare replace exchange %s: %w", kind, err)
	}
	defer stmt.Close()

	for _, it := range items {
		if _, err := stmt.ExecContext(ctx, it.UID, kind, string(it.Raw), it.FetchedAt.UnixNano()); err != nil {
			return fmt.Errorf("save exchange %s: %w", it.UID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace exchange %s: %w", kind, err)
	}
	return nil
}

// Exchange возвращает бумаги вида kind по возрастанию uid.
func (s *Store) Exchange(ctx context.Context, kind string) ([]ExchangeItem, error) {
	rows, err := s.conn.QueryContext(ctx,
		"SELECT uid, kind, raw, fetched_at FROM exchange WHERE kind = ? ORDER BY uid", kind)
	if err != nil {
		return nil, fmt.Errorf("query exchange %s: %w", kind, err)
	}
	defer rows.Close()

	var items []ExchangeItem
	for rows.Next() {
		var it ExchangeItem
		var fetched int64
		if err := rows.Scan(&it.UID, &it.Kind, &it.Raw, &fetched); err != nil {
			return nil, fmt.Errorf("scan exchange: %w", err)
		}
		it.FetchedAt = time.Unix(0, fetched).UTC()
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read exchange %s: %w", kind, err)
	}
	return items, nil
}

// ExchangeItem возвращает бумагу справочника биржи по uid; false — такой нет.
func (s *Store) ExchangeItem(ctx context.Context, uid string) (ExchangeItem, bool, error) {
	var it ExchangeItem
	var fetched int64
	err := s.conn.QueryRowContext(ctx, "SELECT uid, kind, raw, fetched_at FROM exchange WHERE uid = ?", uid).
		Scan(&it.UID, &it.Kind, &it.Raw, &fetched)
	if errors.Is(err, sql.ErrNoRows) {
		return ExchangeItem{}, false, nil
	}
	if err != nil {
		return ExchangeItem{}, false, fmt.Errorf("exchange %s: %w", uid, err)
	}
	it.FetchedAt = time.Unix(0, fetched).UTC()
	return it, true, nil
}
