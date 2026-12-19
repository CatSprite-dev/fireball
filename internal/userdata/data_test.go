package userdata

import (
	"context"
	"errors"
	"github.com/CatSprite-dev/fireball/v2/internal/logging"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/CatSprite-dev/fireball/v2/internal/keychain"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/ui"
)

func TestRemoveData(t *testing.T) {
	keyring.MockInitWithError(errors.New("locked"))
	t.Cleanup(keyring.MockInit)
	t.Setenv("T_INVEST_TOKEN_ALL", "")
	db := cleanupDB(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, db, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log, err := os.OpenFile(filepath.Join(logging.Dir(db), logging.Filename), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	portfolio := ui.NewPortfolioService(load.New(st, "RUB", logger), ReplaceToken, "RUB", logger)
	s := NewDataService(portfolio, db, st, func() { log.Close() })
	if _, err := s.RemoveData(); err == nil {
		t.Fatal("expected keychain error")
	}
	if _, err := st.Accounts(ctx); err != nil {
		t.Fatalf("database unavailable after keychain error: %v", err)
	}
	keyring.MockInit()
	if err := keychain.Save("test"); err != nil {
		t.Fatal(err)
	}
	if warning, err := s.RemoveData(); err != nil || warning != "" {
		t.Fatalf("remove data: %v, %s", err, warning)
	}
	if _, err := keychain.Load(); !errors.Is(err, keychain.ErrNotFound) {
		t.Fatal("credential remains")
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("database still present: %v", err)
	}
	if _, err := log.WriteString("test"); !errors.Is(err, os.ErrClosed) {
		t.Fatal("log not closed")
	}
}

func TestExternalToken(t *testing.T) {
	keyring.MockInit()
	t.Setenv("T_INVEST_TOKEN_ALL", "env")
	if _, err := ReplaceToken("other"); err == nil {
		t.Fatal("replaced external token")
	}
	if _, err := (&DataService{}).RemoveData(); err == nil {
		t.Fatal("accepted removal with external token")
	}
}
