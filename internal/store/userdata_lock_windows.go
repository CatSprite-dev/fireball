package store

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func lockFile(file *os.File) (func(), error) {
	handle := windows.Handle(file.Fd())
	var offset windows.Overlapped
	err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &offset)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return nil, ErrUserDataInUse
	}
	if err != nil {
		return nil, fmt.Errorf("заблокировать пользовательские данные Fireball: %w", err)
	}
	return func() {
		var offset windows.Overlapped
		_ = windows.UnlockFileEx(handle, 0, 1, 0, &offset)
	}, nil
}
