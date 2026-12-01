package load

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
)

// Target — цель Пропорций: бумага (ключ позиции, как в книге), выбранный инструмент uid
// (например, рублёвый или юаневый листинг) и доля в процентах строкой, как ввёл человек.
type Target struct {
	Key    string
	UID    string
	Weight string
}

// targetHistory — за сколько дней качать свечи инструментов и валют из целей, которых не было в базе:
// Пропорциям нужна только последняя цена, история с первой операции не нужна.
const targetHistory = 10

// SaveTargets заменяет цели счёта accountID целиком, в их порядке.
func (l *Loader) SaveTargets(ctx context.Context, accountID string, targets []Target) error {
	rows := make([]store.Target, 0, len(targets))
	for _, t := range targets {
		rows = append(rows, store.Target{AccountID: accountID, Key: t.Key, UID: t.UID, Weight: t.Weight})
	}
	if err := l.st.SaveTargets(ctx, accountID, rows); err != nil {
		return fmt.Errorf("save targets: %w", err)
	}
	return nil
}

// readTargets — цели по счетам и карточки их инструментов из справочника биржи: uid → бумага.
// Инструмента нет в справочнике (сняли с торгов) — карточки нет. Логотипы не фильтруются.
func (l *Loader) readTargets(ctx context.Context) (map[string][]Target, map[string]ExchangeEntry, error) {
	rows, err := l.st.Targets(ctx)
	if err != nil {
		return nil, nil, err
	}
	targets := make(map[string][]Target)
	entries := make(map[string]ExchangeEntry)
	for _, row := range rows {
		targets[row.AccountID] = append(targets[row.AccountID], Target{Key: row.Key, UID: row.UID, Weight: row.Weight})
		if _, ok := entries[row.UID]; ok {
			continue
		}
		item, ok, err := l.st.ExchangeItem(ctx, row.UID)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		if entries[row.UID], err = exchangeEntry(item); err != nil {
			return nil, nil, err
		}
	}
	return targets, entries, nil
}

// targetUIDs — инструменты целей всех счетов, по возрастанию uid.
func (b *book) targetUIDs() []string {
	var result []string
	for _, list := range b.targets {
		for _, t := range list {
			if !slices.Contains(result, t.UID) {
				result = append(result, t.UID)
			}
		}
	}
	slices.Sort(result)
	return result
}

// targetCurrencies — валюты цен целей, кроме base: у облигаций — валюта номинала
// (цена в % от номинала), у остальных — валюта торгов.
func (b *book) targetCurrencies(base string) map[string]bool {
	result := make(map[string]bool)
	for _, uid := range b.targetUIDs() {
		entry, ok := b.targetEntries[uid]
		if !ok {
			continue
		}
		code := entry.Currency
		if entry.Kind == ExchangeBond {
			code = entry.NominalCurrency
		}
		if code = strings.ToUpper(code); code != "" && code != base {
			result[code] = true
		}
	}
	return result
}

// targetCandleUIDs — инструменты целей и биржевые инструменты валют их цен, которых нет в candleUIDs.
// По возрастанию uid.
func (b *book) targetCandleUIDs(base string) []string {
	known := make(map[string]bool)
	for _, uid := range b.candleUIDs(base) {
		known[uid] = true
	}
	uids := b.targetUIDs()
	for code := range b.targetCurrencies(base) {
		if instrument, ok := b.cur.Exchange[code]; ok {
			uids = append(uids, instrument.UID)
		}
	}
	var result []string
	for _, uid := range uids {
		if !known[uid] && !slices.Contains(result, uid) {
			result = append(result, uid)
		}
	}
	slices.Sort(result)
	return result
}

// targetLogos — логотипы инструментов целей, по возрастанию имени.
func (b *book) targetLogos() []string {
	var result []string
	for _, uid := range b.targetUIDs() {
		if entry := b.targetEntries[uid]; entry.Logo != "" && !slices.Contains(result, entry.Logo) {
			result = append(result, entry.Logo)
		}
	}
	slices.Sort(result)
	return result
}

// recentStart — с какого дня качать свечи целей, которых не было в базе.
func recentStart(now time.Time) time.Time {
	return series.Day(now).AddDate(0, 0, -targetHistory)
}

// TargetAccounts — счета, у которых в базе есть цели Пропорций, по возрастанию ID.
func (l *Loader) TargetAccounts(ctx context.Context) ([]string, error) {
	rows, err := l.st.Targets(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, row := range rows {
		if !slices.Contains(ids, row.AccountID) {
			ids = append(ids, row.AccountID)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// SyncTargets докачивает только то, чего не хватает целям счёта accountID: свечи их инструментов
// и курсы их валют, которые ещё ни разу не качались (за targetHistory дней), и логотипы.
// Остальные шаги Sync не запускаются: уже скачанное обновит обычный Sync.
func (l *Loader) SyncTargets(ctx context.Context, accountID string) error {
	if !l.Connected() {
		return ErrNoToken
	}
	targets, entries, err := l.readTargets(ctx)
	if err != nil {
		return err
	}
	currencies, err := l.readCurrencies(ctx)
	if err != nil {
		return err
	}
	cur, err := convert.NewCurrencies(currencies)
	if err != nil {
		return fmt.Errorf("currencies: %w", err)
	}
	b := &book{cur: cur, targets: map[string][]Target{accountID: targets[accountID]}, targetEntries: entries}

	syncedTo, err := l.candlesSyncedTo(ctx)
	if err != nil {
		return err
	}
	var missing []string
	for _, uid := range b.targetCandleUIDs(l.base) {
		if _, ok := syncedTo[uid]; !ok {
			missing = append(missing, uid)
		}
	}
	now := time.Now()
	candlesErr := l.downloadCandles(ctx, candleRequests(missing, recentStart(now), nil), now)
	logosErr := l.downloadLogos(ctx, b.targetLogos(), now)
	return errors.Join(candlesErr, logosErr)
}
