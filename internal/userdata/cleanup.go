package userdata

import (
	"errors"
	"github.com/CatSprite-dev/fireball/v2/internal/logging"
	"os"
	"path/filepath"
)

// validateCleanup вызывается до удаления токена и закрытия базы. После закрытия
// проверяем пути ещё раз, поскольку состав файлов SQLite мог измениться.
func validateCleanup(dbPath string) error {
	return processCleanup(dbPath, false)
}

func cleanupFiles(dbPath string) error {
	return processCleanup(dbPath, true)
}

func processCleanup(dbPath string, remove bool) (err error) {
	cfg, err := os.UserConfigDir()
	if err != nil || os.Getenv("FIREBALL_DB") != "" || dbPath != filepath.Join(cfg, "Fireball Outcome", "fireball.db") {
		return errors.New("Автоматическое удаление доступно только для стандартной папки данных Fireball")
	}

	dir := filepath.Dir(dbPath)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return errors.New("Не удалось проверить папку данных Fireball")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return logging.WithoutPath("open cleanup directory", err)
	}
	defer func() {
		root.Close()
		if remove && err == nil {
			// Remove удалит только пустой каталог. На Windows сначала закрываем Root.
			if current, checkErr := os.Lstat(dir); checkErr == nil && os.SameFile(info, current) {
				_ = os.Remove(dir)
			}
		}
	}()
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		return errors.New("Папка данных Fireball изменилась")
	}

	db := filepath.Base(dbPath)
	logs := filepath.Base(logging.Dir(dbPath))
	log := filepath.Join(logs, logging.Filename)
	names := []string{log + ".1", log}
	for _, path := range []string{db + ".resync", db} {
		names = append(names, path, path+"-wal", path+"-shm", path+"-journal")
	}
	// Не идём по ссылке на каталог logs и не удаляем пользовательские файлы
	// по маске. Файлы журналов могут отсутствовать после закрытия SQLite.
	if stat, err := root.Lstat(logs); !os.IsNotExist(err) && (err != nil || !stat.IsDir()) {
		return errors.New("Не удалось проверить папку логов Fireball")
	}
	for _, name := range names {
		stat, err := root.Lstat(name)
		if !os.IsNotExist(err) && (err != nil || !stat.Mode().IsRegular()) {
			return errors.New("Не удалось проверить файлы Fireball")
		}
	}
	if !remove {
		return nil
	}
	for _, name := range names {
		if err := root.Remove(name); err != nil && !os.IsNotExist(err) {
			return logging.WithoutPath("remove Fireball file", err)
		}
	}
	// Оставляем каталоги с посторонними файлами.
	_ = root.Remove(logs)
	return nil
}
