package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/url"

	_ "modernc.org/sqlite"
)

type Store struct {
	conn   *sql.DB
	path   string
	logger *slog.Logger
}

// Open открывает базу по пути path и доводит схему до последней версии.
func Open(ctx context.Context, path string, logger *slog.Logger) (*Store, error) {
	val := url.Values{}
	val.Add("_pragma", "journal_mode(WAL)")
	val.Add("_pragma", "busy_timeout(5000)")
	val.Add("_pragma", "foreign_keys(1)")

	conn, err := sql.Open("sqlite", path+"?"+val.Encode())
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	conn.SetMaxOpenConns(1)

	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{conn: conn, path: path, logger: logger}
	if err := s.migrate(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.conn.Close()
}
