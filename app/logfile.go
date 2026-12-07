package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	logName    = "fireball.log"
	logMaxSize = 5 << 20
)

// logDir — папка лога: logs/ рядом с базой.
func logDir(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "logs")
}

// openLog открывает fireball.log в dir на дозапись. Файл больше maxSize становится fireball.log.1
// (прежний .1 удаляется), и лог начинается заново. В тексте ошибки нет пути: в нём имя пользователя.
func openLog(dir string, maxSize int64) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, withoutPath("create log dir", err)
	}
	path := filepath.Join(dir, logName)
	if info, err := os.Stat(path); err == nil && info.Size() > maxSize {
		if err := os.Remove(path + ".1"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, withoutPath("remove old log", err)
		}
		if err := os.Rename(path, path+".1"); err != nil {
			return nil, withoutPath("rotate log", err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, withoutPath("open log", err)
	}
	return f, nil
}

func withoutPath(op string, err error) error {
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

// withLogFile даёт writer в stderr и в файл лога. Файл не открылся: writer только в stderr
// и одна строка Warn об этом; closeLog закрывает файл, если он есть.
func withLogFile(stderr io.Writer, dir string, maxSize int64) (w io.Writer, closeLog func()) {
	f, err := openLog(dir, maxSize)
	if err != nil {
		newLogger(stderr, slog.LevelInfo).Warn("log file not opened", "error", err)
		return stderr, func() {}
	}
	return io.MultiWriter(f, bestEffort{stderr}), func() { f.Close() }
}

func newLogger(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}

// LogService — кнопка «Открыть папку с логом» в настройках.
type LogService struct {
	dir string
}

// OpenLogFolder открывает папку лога в Finder или Проводнике.
func (s *LogService) OpenLogFolder() error {
	if err := application.Get().Browser.OpenFile(s.dir); err != nil {
		return withoutPath("open log folder", err)
	}
	return nil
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
