package keychain

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestKeychain(t *testing.T) {
	keyring.MockInit()

	if _, err := Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("пустое хранилище: err = %v, want ErrNotFound", err)
	}
	if err := Save("first"); err != nil {
		t.Fatal(err)
	}
	if err := Save("second"); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || got != "second" {
		t.Errorf("Load = %q, %v; want second", got, err)
	}
}
