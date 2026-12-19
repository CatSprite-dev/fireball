package userdata

import (
	"github.com/CatSprite-dev/fireball/v2/internal/logging"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cleanupDB(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("FIREBALL_DB", "")
	for _, name := range []string{"HOME", "AppData", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	cfg, err := os.UserConfigDir()
	local, relErr := filepath.Rel(home, cfg)
	if err != nil || relErr != nil || !filepath.IsLocal(local) {
		t.Fatalf("unexpected config directory %q: %v", cfg, err)
	}
	dir := filepath.Join(cfg, "Fireball Outcome")
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "fireball.db")
}

func TestCleanupWithoutLogs(t *testing.T) {
	db := cleanupDB(t)
	if err := os.Remove(logging.Dir(db)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cleanupFiles(db); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Dir(db)); !os.IsNotExist(err) {
		t.Errorf("empty app directory remains: %v", err)
	}
}

func TestCleanupFiles(t *testing.T) {
	db := cleanupDB(t)
	log := filepath.Join(logging.Dir(db), logging.Filename)
	owned := []string{
		db, db + "-wal", db + "-shm", db + "-journal",
		db + ".resync", db + ".resync-wal", db + ".resync-shm", db + ".resync-journal",
		log, log + ".1",
	}
	others := []string{db + ".backup", log + ".copy"}
	for _, path := range append(owned, others...) {
		if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := validateCleanup(db); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(db); err != nil {
		t.Fatal(err)
	}
	if err := cleanupFiles(db); err != nil {
		t.Fatal(err)
	}
	for _, path := range owned {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("file %q remains: %v", path, err)
		}
	}
	for _, path := range others {
		if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
			t.Errorf("unrelated file %q changed: %v", path, err)
		}
	}
}

func TestCleanupRejectsUnsafePaths(t *testing.T) {
	for _, kind := range []string{"override", "unexpected", "logs", "file", "directory", "root"} {
		t.Run(kind, func(t *testing.T) {
			db := cleanupDB(t)
			other := t.TempDir()
			switch kind {
			case "override":
				t.Setenv("FIREBALL_DB", db)
			case "unexpected":
				db = filepath.Join(other, "fireball.db")
			case "directory":
				if err := os.Mkdir(db+".resync", 0o700); err != nil {
					t.Fatal(err)
				}
			default:
				link := map[string]string{"root": filepath.Dir(db), "logs": logging.Dir(db), "file": db + "-wal"}[kind]
				if kind != "file" {
					if err := os.Rename(link, link+".saved"); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink(other, link); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			if err := os.WriteFile(db, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			if validateCleanup(db) == nil || cleanupFiles(db) == nil {
				t.Fatal("unsafe cleanup accepted")
			}
			if data, err := os.ReadFile(db); err != nil || string(data) != "keep" {
				t.Fatalf("database changed: %v", err)
			}
		})
	}
}

func TestUninstallerPreservesUnrelatedFiles(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "app", "build", "windows", "nsis", "project.nsi"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(script), "\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "rmdir /r") {
			t.Errorf("unsafe recursive removal: %s", line)
		}
	}
}
