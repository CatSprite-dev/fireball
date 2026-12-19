package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var ErrUserDataInUse = errors.New("Папка данных Fireball занята: приложение уже запущено или обновляется")

// LockUserData защищает общую запись Keychain и базу. Файл лежит рядом с
// каталогом данных и остаётся на месте, чтобы удаление данных не сняло блокировку.
func LockUserData() (func(), error) {
	dir, err := userConfigDir()
	if err != nil {
		return nil, fmt.Errorf("найти папку данных Fireball: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("создать папку данных Fireball: %w", err)
	}
	return lockUserDataFile(filepath.Join(dir, appDir+".lock"))
}

func lockUserDataFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("открыть файл блокировки Fireball: %w", err)
	}
	unlock, err := lockFile(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return sync.OnceFunc(func() {
		unlock()
		_ = file.Close()
	}), nil
}
