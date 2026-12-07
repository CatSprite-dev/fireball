package main

import (
	"bytes"
	"errors"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failWriter struct{}

func (failWriter) Write(p []byte) (int, error) {
	return 0, errors.New("no console")
}

func TestLogFileWrittenWhenStderrFails(t *testing.T) {
	dir := t.TempDir()
	w, closeLog := withLogFile(failWriter{}, dir, logMaxSize)
	newLogger(w, slog.LevelInfo).Info("hello")
	closeLog()

	data, err := os.ReadFile(filepath.Join(dir, logName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hello") {
		t.Fatalf("log file is empty: %q", data)
	}
}

func TestLogDir(t *testing.T) {
	db := filepath.Join("data", "Fireball Outcome", "fireball.db")
	if got, want := logDir(db), filepath.Join("data", "Fireball Outcome", "logs"); got != want {
		t.Errorf("logDir = %q, want %q", got, want)
	}
}

func TestOpenLogWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	var stderr bytes.Buffer
	w, closeLog := withLogFile(&stderr, dir, logMaxSize)
	newLogger(w, slog.LevelInfo).Info("sync done", "accounts", 3)
	closeLog()

	got, err := os.ReadFile(filepath.Join(dir, logName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "level=INFO msg=\"sync done\" accounts=3") {
		t.Errorf("log file = %q", got)
	}
	if stderr.String() != string(got) {
		t.Errorf("stderr = %q, file = %q: want the same lines", stderr.String(), got)
	}
}

func TestOpenLogAppends(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, logName)
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openLog(dir, logMaxSize)
	if err != nil {
		t.Fatalf("openLog: %v", err)
	}
	f.WriteString("new\n")
	f.Close()

	if got, _ := os.ReadFile(path); string(got) != "old\nnew\n" {
		t.Errorf("log = %q, want old line kept", got)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Errorf("small log rotated: %v", err)
	}
}

func TestOpenLogRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, logName)
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".1", []byte("older"), 0o600); err != nil {
		t.Fatal(err)
	}

	f, err := openLog(dir, 5)
	if err != nil {
		t.Fatalf("openLog: %v", err)
	}
	f.WriteString("fresh\n")
	f.Close()

	if got, _ := os.ReadFile(path); string(got) != "fresh\n" {
		t.Errorf("log = %q, want a new file", got)
	}
	if got, _ := os.ReadFile(path + ".1"); string(got) != "0123456789" {
		t.Errorf("log.1 = %q, want the previous log", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("files in log dir = %d, want 2", len(entries))
	}
}

func TestOpenLogUnavailableDir(t *testing.T) {
	// Папку лога не создать: на её месте файл.
	parent := t.TempDir()
	blocked := filepath.Join(parent, "logs")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	f, err := openLog(blocked, logMaxSize)
	if err == nil {
		f.Close()
		t.Fatal("want error when log dir is a file")
	}
	if strings.Contains(err.Error(), parent) {
		t.Errorf("error %q contains the path", err)
	}

	var stderr bytes.Buffer
	w, closeLog := withLogFile(&stderr, blocked, logMaxSize)
	newLogger(w, slog.LevelInfo).Info("sync done")
	closeLog()
	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "level=WARN msg=\"log file not opened\"") ||
		!strings.Contains(lines[1], "msg=\"sync done\"") {
		t.Errorf("stderr = %q, want one Warn and then the log", stderr.String())
	}
}

func TestStandardLogToFile(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	w, closeLog := withLogFile(&stderr, dir, logMaxSize)
	orig := slog.Default()
	slog.SetDefault(newLogger(w, slog.LevelInfo))
	t.Cleanup(func() { slog.SetDefault(orig) })

	log.Printf("[WebView2] Environment created successfully\n")
	closeLog()

	got, _ := os.ReadFile(filepath.Join(dir, logName))
	if !strings.Contains(string(got), `level=INFO msg="[WebView2] Environment created successfully"`) {
		t.Errorf("log file = %q", got)
	}
}

func TestWailsLoggerWarnOnly(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	w, closeLog := withLogFile(&stderr, dir, logMaxSize)
	wails := newLogger(w, slog.LevelWarn)
	wails.Info("[AssetFileServerFS] Handling request", "url", "/assets/index.js")
	wails.Error("window error")
	closeLog()

	got, _ := os.ReadFile(filepath.Join(dir, logName))
	if strings.Contains(string(got), "Handling request") || !strings.Contains(string(got), `level=ERROR msg="window error"`) {
		t.Errorf("log file = %q, want only the error", got)
	}
}
