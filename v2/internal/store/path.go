package store

import (
	"fmt"
	"os"
	"path/filepath"
)

// appDir — папка программы внутри папки данных пользователя.
const appDir = "Fireball Outcome"

// userConfigDir подменяется в тестах, чтобы не писать в настоящую папку пользователя.
var userConfigDir = os.UserConfigDir

// Path — путь к базе: FIREBALL_DB, если задана (для разработки), иначе fireball.db в папке данных
// пользователя (macOS ~/Library/Application Support/Fireball Outcome, Windows %AppData%\Fireball Outcome).
// Папку базы создаёт, если её нет.
func Path() (string, error) {
	path := os.Getenv("FIREBALL_DB")
	if path == "" {
		dir, err := userConfigDir()
		if err != nil {
			return "", fmt.Errorf("find user data dir: %w", err)
		}
		path = filepath.Join(dir, appDir, "fireball.db")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create db dir: %w", err)
	}
	return path, nil
}
