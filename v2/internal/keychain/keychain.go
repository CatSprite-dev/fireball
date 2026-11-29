// Package keychain — токен брокера в системном хранилище паролей (macOS Keychain,
// Windows Credential Manager, Linux Secret Service). Оболочка, как store: ядро про неё не знает.
package keychain

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

const (
	service = "fireball"
	key     = "tinvest-token"
)

// ErrNotFound — токена в хранилище нет.
var ErrNotFound = errors.New("token not found in keychain")

// Load возвращает сохранённый токен или ErrNotFound.
func Load() (string, error) {
	token, err := keyring.Get(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("load token from keychain: %w", err)
	}
	return token, nil
}

// Save сохраняет токен, заменяя прежний.
func Save(token string) error {
	if err := keyring.Set(service, key, token); err != nil {
		return fmt.Errorf("save token to keychain: %w", err)
	}
	return nil
}
