package load

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

var excludedAccountTypes = map[string]bool{
	"ACCOUNT_TYPE_DFA": true,
}

// syncAccounts сохраняет в базу все счета брокера как есть, без фильтра.
func (l *Loader) syncAccounts(ctx context.Context) error {
	accounts, err := l.client.GetAccounts(ctx, tinvest.AccountStatusAll)
	if err != nil {
		return fmt.Errorf("get accounts: %w", err)
	}

	rows := make([]store.Account, 0, len(accounts))
	for _, acc := range accounts {
		raw, err := json.Marshal(acc)
		if err != nil {
			return fmt.Errorf("marshal account %s: %w", acc.ID, err)
		}
		rows = append(rows, store.Account{ID: acc.ID, Raw: raw})
	}

	if err := l.st.SaveAccounts(ctx, rows); err != nil {
		return fmt.Errorf("save accounts: %w", err)
	}
	return nil
}

// readAccounts читает счета из базы.
func (l *Loader) readAccounts(ctx context.Context) ([]tinvest.Account, error) {
	rows, err := l.st.Accounts(ctx)
	if err != nil {
		return nil, err
	}

	accounts := make([]tinvest.Account, 0, len(rows))
	for _, row := range rows {
		var acc tinvest.Account
		if err := json.Unmarshal(row.Raw, &acc); err != nil {
			return nil, fmt.Errorf("unmarshal account %s: %w", row.ID, err)
		}
		accounts = append(accounts, acc)
	}
	return accounts, nil
}

func filterAccounts(accounts []tinvest.Account) []tinvest.Account {
	var supported []tinvest.Account
	for _, acc := range accounts {
		if excludedAccountTypes[acc.Type] {
			continue
		}
		supported = append(supported, acc)
	}
	return supported
}
