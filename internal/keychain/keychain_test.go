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

func TestReplaceAndRestore(t *testing.T) {
	keyring.MockInit()
	if err := keyring.Set(service, "other", "unrelated"); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"", "old"} {
		if old != "" {
			if err := Save(old); err != nil {
				t.Fatal(err)
			}
		}
		restore, err := Replace("new")
		if err != nil {
			t.Fatal(err)
		}
		if got, err := Load(); err != nil || got != "new" {
			t.Fatal("new token not stored")
		}
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		got, err := Load()
		if old == "" && !errors.Is(err, ErrNotFound) || old != "" && (err != nil || got != old) {
			t.Fatal("previous keychain state not restored")
		}
	}
	for range 2 {
		if err := Delete(); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := keyring.Get(service, "other"); err != nil || got != "unrelated" {
		t.Fatal("unrelated credential changed")
	}
}

func TestKeychainUnavailable(t *testing.T) {
	failure := errors.New("locked")
	keyring.MockInitWithError(failure)
	t.Cleanup(keyring.MockInit)
	if restore, err := Replace("new"); !errors.Is(err, failure) || restore != nil {
		t.Fatal("expected failure before replacement")
	}
	if err := Delete(); !errors.Is(err, failure) {
		t.Fatalf("delete: %v", err)
	}
}
