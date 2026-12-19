package logging

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

const (
	Filename = "fireball.log"
	MaxSize  = 5 << 20
)

// Dir — папка лога: logs/ рядом с базой.
func Dir(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "logs")
}

// openLog открывает fireball.log в dir на дозапись. Файл больше maxSize становится fireball.log.1
// (прежний .1 удаляется), и лог начинается заново. В тексте ошибки нет пути: в нём имя пользователя.
func openLog(dir string, maxSize int64) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, WithoutPath("create log dir", err)
	}
	path := filepath.Join(dir, Filename)
	if info, err := os.Stat(path); err == nil && info.Size() > maxSize {
		if err := os.Remove(path + ".1"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, WithoutPath("remove old log", err)
		}
		if err := os.Rename(path, path+".1"); err != nil {
			return nil, WithoutPath("rotate log", err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, WithoutPath("open log", err)
	}
	return f, nil
}

func WithoutPath(op string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		err = le.Err
	}
	return fmt.Errorf("%s: %w", op, err)
}

// WithFile даёт writer в stderr и в файл лога. Файл не открылся: writer только в stderr
// и одна строка Warn об этом; closeLog закрывает файл, если он есть.
func WithFile(stderr io.Writer, dir string, maxSize int64) (w io.Writer, closeLog func()) {
	f, err := openLog(dir, maxSize)
	if err != nil {
		NewLogger(stderr, slog.LevelInfo).Warn("log file not opened", "error", err)
		return stderr, func() {}
	}
	return io.MultiWriter(f, bestEffort{stderr}), func() { f.Close() }
}

func NewLogger(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}

// bestEffort пишет во вложенный writer и молчит об ошибках:
// в Windows-сборке нет консоли, и запись в stderr всегда падает.
type bestEffort struct {
	w io.Writer
}

func (b bestEffort) Write(p []byte) (int, error) {
	b.w.Write(p)
	return len(p), nil
}
