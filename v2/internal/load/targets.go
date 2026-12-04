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

// SaveTargets заменяет цели счёта accountID целиком, в их порядке. Возвращает добавленные этим сохранением
// инструменты (uid, которых не было в прежних целях счёта), по возрастанию: их свечи могут быть старыми,
// SyncTargets докачивает их по сегодняшний день.
func (l *Loader) SaveTargets(ctx context.Context, accountID string, targets []Target) ([]string, error) {
	prev, err := l.st.Targets(ctx)
	if err != nil {
		return nil, fmt.Errorf("read targets: %w", err)
	}
	was := make(map[string]bool)
	for _, row := range prev {
		if row.AccountID == accountID {
			was[row.UID] = true
		}
	}
	rows := make([]store.Target, 0, len(targets))
	var added []string
	for _, t := range targets {
		rows = append(rows, store.Target{AccountID: accountID, Key: t.Key, UID: t.UID, Weight: t.Weight})
		if !was[t.UID] && !slices.Contains(added, t.UID) {
			added = append(added, t.UID)
		}
	}
	if err := l.st.SaveTargets(ctx, accountID, rows); err != nil {
		return nil, fmt.Errorf("save targets: %w", err)
	}
	slices.Sort(added)
	return added, nil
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
		if code := priceCurrency(entry); code != "" && code != base {
			result[code] = true
		}
	}
	return result
}

// priceCurrency — валюта цены инструмента: у облигаций — валюта номинала, у остальных — валюта торгов.
func priceCurrency(entry ExchangeEntry) string {
	if entry.Kind == ExchangeBond {
		return strings.ToUpper(entry.NominalCurrency)
	}
	return strings.ToUpper(entry.Currency)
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
// и курсы их валют, которые ещё ни разу не качались (за targetHistory дней), и логотипы. Инструменты added
// (добавлены в цели последним SaveTargets) и курсы валют их цен докачиваются от synced_to по сегодняшний
// день: свечи могли остаться с утра или с тех пор, как бумагу убрали из целей, а цена лота — свеча × курс. Остальные шаги Sync не запускаются:
// уже скачанное обновит обычный Sync.
func (l *Loader) SyncTargets(ctx context.Context, accountID string, added []string) error {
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
	var uids []string
	for _, uid := range b.targetCandleUIDs(l.base) {
		if _, ok := syncedTo[uid]; !ok {
			uids = append(uids, uid)
		}
	}
	for _, uid := range added {
		refresh := []string{uid}
		if entry, ok := entries[uid]; ok {
			if code := priceCurrency(entry); code != "" && code != l.base {
				if instrument, ok := cur.Exchange[code]; ok {
					refresh = append(refresh, instrument.UID)
				}
			}
		}
		for _, uid := range refresh {
			if !slices.Contains(uids, uid) {
				uids = append(uids, uid)
			}
		}
	}
	slices.Sort(uids)
	now := time.Now()
	candlesErr := l.downloadCandles(ctx, candleRequests(uids, recentStart(now), syncedTo), now)
	logosErr := l.downloadLogos(ctx, b.targetLogos(), now)
	return errors.Join(candlesErr, logosErr)
}
