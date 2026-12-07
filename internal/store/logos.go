package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Logo — логотип бумаги: имя файла у брокера, картинка и когда скачана.
// NotFound — у брокера такого логотипа нет; Image тогда пустой.
type Logo struct {
	Name      string
	Image     []byte
	FetchedAt time.Time
	NotFound  bool
}

// SaveLogos записывает логотипы одной транзакцией; логотип с тем же именем перезаписывается.
func (s *Store) SaveLogos(ctx context.Context, logos []Logo) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save logos: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO logos (name, image, fetched_at, not_found) VALUES (?, ?, ?, ?) "+
			"ON CONFLICT(name) DO UPDATE SET image = excluded.image, fetched_at = excluded.fetched_at, not_found = excluded.not_found")
	if err != nil {
		return fmt.Errorf("prepare save logos: %w", err)
	}
	defer stmt.Close()

	for _, l := range logos {
		notFound := 0
		if l.NotFound {
			notFound = 1
		}
		if _, err := stmt.ExecContext(ctx, l.Name, l.Image, l.FetchedAt.UnixNano(), notFound); err != nil {
			return fmt.Errorf("save logo %s: %w", l.Name, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save logos: %w", err)
	}
	return nil
}

// LogoStates возвращает все записи логотипов без картинок, по возрастанию имени.
func (s *Store) LogoStates(ctx context.Context) ([]Logo, error) {
	rows, err := s.conn.QueryContext(ctx, "SELECT name, fetched_at, not_found FROM logos ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("query logos: %w", err)
	}
	defer rows.Close()

	var logos []Logo
	for rows.Next() {
		var l Logo
		var fetched, notFound int64
		if err := rows.Scan(&l.Name, &fetched, &notFound); err != nil {
			return nil, fmt.Errorf("scan logo: %w", err)
		}
		l.FetchedAt = time.Unix(0, fetched).UTC()
		l.NotFound = notFound != 0
		logos = append(logos, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read logos: %w", err)
	}
	return logos, nil
}

// LogoImage возвращает картинку логотипа name; false — логотипа нет в базе или у брокера.
func (s *Store) LogoImage(ctx context.Context, name string) ([]byte, bool, error) {
	var image []byte
	err := s.conn.QueryRowContext(ctx, "SELECT image FROM logos WHERE name = ? AND not_found = 0", name).Scan(&image)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("logo %s: %w", name, err)
	}
	return image, len(image) > 0, nil
}
