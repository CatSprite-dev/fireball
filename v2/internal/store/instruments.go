package store

import (
	"context"
	"fmt"
	"time"
)

// Instrument — запись справочника брокера: uid, вид (currency, indicative, instrument), сырой JSON
// и когда получена. NotFound — брокер ответил, что такого инструмента нет; Raw тогда пустой.
type Instrument struct {
	UID       string
	Kind      string
	Raw       []byte
	FetchedAt time.Time
	NotFound  bool
}

// SaveInstruments записывает инструменты одной транзакцией; инструмент с тем же uid перезаписывается.
func (s *Store) SaveInstruments(ctx context.Context, instruments []Instrument) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save instruments: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO instruments (uid, kind, raw, fetched_at, not_found) VALUES (?, ?, ?, ?, ?) "+
			"ON CONFLICT(uid) DO UPDATE SET kind = excluded.kind, raw = excluded.raw, "+
			"fetched_at = excluded.fetched_at, not_found = excluded.not_found")
	if err != nil {
		return fmt.Errorf("prepare save instruments: %w", err)
	}
	defer stmt.Close()

	for _, in := range instruments {
		notFound := 0
		if in.NotFound {
			notFound = 1
		}
		if _, err := stmt.ExecContext(ctx, in.UID, in.Kind, string(in.Raw), in.FetchedAt.UnixNano(), notFound); err != nil {
			return fmt.Errorf("save instrument %s: %w", in.UID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save instruments: %w", err)
	}
	return nil
}

// Instruments возвращает инструменты вида kind по возрастанию uid.
func (s *Store) Instruments(ctx context.Context, kind string) ([]Instrument, error) {
	rows, err := s.conn.QueryContext(ctx,
		"SELECT uid, kind, raw, fetched_at, not_found FROM instruments WHERE kind = ? ORDER BY uid", kind)
	if err != nil {
		return nil, fmt.Errorf("query instruments %s: %w", kind, err)
	}
	defer rows.Close()

	var instruments []Instrument
	for rows.Next() {
		var in Instrument
		var fetched, notFound int64
		if err := rows.Scan(&in.UID, &in.Kind, &in.Raw, &fetched, &notFound); err != nil {
			return nil, fmt.Errorf("scan instrument: %w", err)
		}
		in.FetchedAt = time.Unix(0, fetched).UTC()
		in.NotFound = notFound != 0
		instruments = append(instruments, in)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read instruments %s: %w", kind, err)
	}
	return instruments, nil
}
