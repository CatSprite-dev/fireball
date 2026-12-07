package store

import (
	"context"
	"fmt"
	"time"
)

// BondCard — карточка облигации брокера: uid, сырой JSON и когда получена. Отдельно от instruments:
// там у того же uid карточка инструмента из операций, и запись одной затёрла бы другую.
// NotFound — брокер ответил, что такой облигации нет; Raw тогда пустой.
type BondCard struct {
	UID       string
	Raw       []byte
	FetchedAt time.Time
	NotFound  bool
}

// SaveBondCards записывает карточки одной транзакцией; карточка с тем же uid перезаписывается.
func (s *Store) SaveBondCards(ctx context.Context, cards []BondCard) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save bonds: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO bonds (uid, raw, fetched_at, not_found) VALUES (?, ?, ?, ?) "+
			"ON CONFLICT(uid) DO UPDATE SET raw = excluded.raw, fetched_at = excluded.fetched_at, not_found = excluded.not_found")
	if err != nil {
		return fmt.Errorf("prepare save bonds: %w", err)
	}
	defer stmt.Close()

	for _, c := range cards {
		notFound := 0
		if c.NotFound {
			notFound = 1
		}
		if _, err := stmt.ExecContext(ctx, c.UID, string(c.Raw), c.FetchedAt.UnixNano(), notFound); err != nil {
			return fmt.Errorf("save bond %s: %w", c.UID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save bonds: %w", err)
	}
	return nil
}

// BondCards возвращает все карточки облигаций по возрастанию uid.
func (s *Store) BondCards(ctx context.Context) ([]BondCard, error) {
	rows, err := s.conn.QueryContext(ctx, "SELECT uid, raw, fetched_at, not_found FROM bonds ORDER BY uid")
	if err != nil {
		return nil, fmt.Errorf("query bonds: %w", err)
	}
	defer rows.Close()

	var cards []BondCard
	for rows.Next() {
		var c BondCard
		var fetched, notFound int64
		if err := rows.Scan(&c.UID, &c.Raw, &fetched, &notFound); err != nil {
			return nil, fmt.Errorf("scan bond: %w", err)
		}
		c.FetchedAt = time.Unix(0, fetched).UTC()
		c.NotFound = notFound != 0
		cards = append(cards, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read bonds: %w", err)
	}
	return cards, nil
}
