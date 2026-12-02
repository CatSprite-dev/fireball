package load

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

func TestUIDsByKey(t *testing.T) {
	trade := func(instrumentUID, assetUID string, date time.Time) ledger.Event {
		return ledger.Event{
			Date:           date,
			OperationKind:  ledger.KindBuy,
			InstrumentUID:  instrumentUID,
			AssetUID:       assetUID,
			InstrumentKind: ledger.InstrumentShare,
		}
	}
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 12, 0, 0, 0, time.UTC) }

	events := []ledger.Event{
		trade("old-listing", "asset-a", day(1)),
		trade("new-listing", "asset-a", day(5)),
		trade("old-listing", "asset-a", day(3)),
		trade("zeta", "asset-b", day(2)),
		trade("alpha", "asset-b", day(2)),
	}

	got := uidsByKey(events, nil)

	want := map[string][]string{
		"asset-a": {"new-listing", "old-listing"},
		"asset-b": {"alpha", "zeta"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d keys, want %d: %v", len(got), len(want), got)
	}
	for key, w := range want {
		if !slices.Equal(got[key], w) {
			t.Errorf("%s: got %v, want %v", key, got[key], w)
		}
	}
}

// Закрытый счёт: Closed и без портфеля; открытый — с портфелем.
func TestReadBookClosed(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	account := func(id string, status tinvest.AccountStatus) store.Account {
		raw, _ := json.Marshal(tinvest.Account{ID: id, Type: "ACCOUNT_TYPE_TINKOFF", Status: string(status)})
		return store.Account{ID: id, Raw: raw}
	}
	if err := st.SaveAccounts(ctx, []store.Account{account("open", tinvest.AccountStatusOpen), account("closed", tinvest.AccountStatusClosed)}); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePortfolios(ctx, []store.Portfolio{{AccountID: "open", Raw: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}

	b, err := New(st, "RUB", logger).readBook(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range b.accounts {
		if a.Closed != (a.Account.ID == "closed") || a.Closed != (a.Portfolio == nil) {
			t.Errorf("%s: closed %v, портфель %v", a.Account.ID, a.Closed, a.Portfolio != nil)
		}
	}
	if len(b.accounts) != 2 {
		t.Errorf("счетов %d, want 2", len(b.accounts))
	}
}
