package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPathFromEnv(t *testing.T) {
	want := filepath.Join(t.TempDir(), "dev", "fireball.db")
	t.Setenv("FIREBALL_DB", want)

	got, err := Path()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Dir(want)); err != nil {
		t.Errorf("db dir not created: %v", err)
	}
}

func TestPathDefault(t *testing.T) {
	t.Setenv("FIREBALL_DB", "")
	base := t.TempDir()
	stubConfigDir(t, func() (string, error) { return base, nil })

	got, err := Path()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join(base, "Fireball Outcome", "fireball.db"); got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	info, err := os.Stat(filepath.Join(base, "Fireball Outcome"))
	if err != nil {
		t.Fatalf("db dir not created: %v", err)
	}
	// На Windows права папки так не задаются.
	if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o700 {
		t.Errorf("db dir perm = %o, want 700", perm)
	}
}

func TestPathNoConfigDir(t *testing.T) {
	t.Setenv("FIREBALL_DB", "")
	stubConfigDir(t, func() (string, error) { return "", errors.New("no home") })

	if _, err := Path(); err == nil {
		t.Fatal("want error when user data dir is unknown")
	}
}

func stubConfigDir(t *testing.T, f func() (string, error)) {
	t.Helper()
	orig := userConfigDir
	userConfigDir = f
	t.Cleanup(func() { userConfigDir = orig })
}
