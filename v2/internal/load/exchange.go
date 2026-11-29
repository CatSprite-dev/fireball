package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Виды бумаг в справочнике биржи; совпадают с группами позиций в окне.
const (
	ExchangeShare = "share"
	ExchangeBond  = "bond"
	ExchangeEtf   = "etf"
)

// ExchangeEntry — бумага биржи для поиска и Пропорций. Полная карточка брокера — в базе.
type ExchangeEntry struct {
	UID          string
	Key          string // ключ позиции, как в книге: assetUid
	Ticker       string
	Name         string
	Kind         string // ExchangeShare, ExchangeBond, ExchangeEtf
	Lot          int
	Currency     string
	Logo         string // имя файла логотипа в базе; пусто — логотипа нет или он ещё не скачан
	Color        string
	BuyAvailable bool // брокер даёт купить
	ForQual      bool // только для квалифицированных инвесторов
}

// exchangeSource — источник справочника биржи в таблице sync_state; ключ — вид бумаг.
const exchangeSource = "exchange"

// syncExchange заменяет справочник биржи: акции, облигации и фонды, которыми торгует брокер.
// Каждый список заменяется целиком и не чаще раза в день: скачанный сегодня вид пропускается.
// Ошибка одного списка не мешает остальным; не скачанный список запрашивается снова при следующем Sync.
func (l *Loader) syncExchange(ctx context.Context) error {
	now := time.Now()
	states, err := l.st.SyncStates(ctx, exchangeSource)
	if err != nil {
		return err
	}
	today := series.Day(now).Format(time.DateOnly)
	fresh := make(map[string]bool, len(states))
	for _, st := range states {
		fresh[st.Key] = st.SyncedTo == today
	}

	api := l.api()
	var errs []error
	if !fresh[ExchangeShare] {
		errs = append(errs, syncExchangeOf(ctx, l, ExchangeShare, func(ctx context.Context) ([]tinvest.Share, error) {
			return api.GetShares(ctx, tinvest.InstrumentStatusBase)
		}, func(s tinvest.Share) string { return s.UID }, now, today))
	}
	if !fresh[ExchangeBond] {
		errs = append(errs, syncExchangeOf(ctx, l, ExchangeBond, func(ctx context.Context) ([]tinvest.Bond, error) {
			return api.GetBonds(ctx, tinvest.InstrumentStatusBase)
		}, func(b tinvest.Bond) string { return b.UID }, now, today))
	}
	if !fresh[ExchangeEtf] {
		errs = append(errs, syncExchangeOf(ctx, l, ExchangeEtf, func(ctx context.Context) ([]tinvest.Etf, error) {
			return api.GetEtfs(ctx, tinvest.InstrumentStatusBase)
		}, func(e tinvest.Etf) string { return e.UID }, now, today))
	}
	return errors.Join(errs...)
}

// syncExchangeOf скачивает список вида kind, заменяет его в базе и отмечает в sync_state день today.
func syncExchangeOf[T any](ctx context.Context, l *Loader, kind string, fetch func(context.Context) ([]T, error), uid func(T) string, now time.Time, today string) error {
	start := time.Now()
	list, err := fetch(ctx)
	if err != nil {
		return fmt.Errorf("exchange %s: %w", kind, err)
	}
	fetched := time.Since(start)

	items := make([]store.ExchangeItem, 0, len(list))
	size := 0
	for _, item := range list {
		raw, err := json.Marshal(item)
		if err != nil {
			return fmt.Errorf("marshal %s %s: %w", kind, uid(item), err)
		}
		size += len(raw)
		items = append(items, store.ExchangeItem{UID: uid(item), Raw: raw, FetchedAt: now})
	}
	if err := l.st.ReplaceExchange(ctx, kind, items); err != nil {
		return fmt.Errorf("save exchange %s: %w", kind, err)
	}
	if err := l.st.SaveSyncStates(ctx, []store.SyncState{{Source: exchangeSource, Key: kind, SyncedTo: today}}); err != nil {
		return fmt.Errorf("save exchange %s state: %w", kind, err)
	}
	l.logger.Info("exchange synced", "kind", kind, "count", len(items), "bytes", size,
		"fetch", fetched.Round(time.Millisecond), "duration", time.Since(start).Round(time.Millisecond))
	return nil
}

// readExchange читает справочник биржи из базы. logos — скачанные логотипы: остальные имена стираются.
func (l *Loader) readExchange(ctx context.Context, logos map[string]bool) ([]ExchangeEntry, error) {
	shares, err := readExchangeOf[tinvest.Share](ctx, l.st, ExchangeShare)
	if err != nil {
		return nil, err
	}
	bonds, err := readExchangeOf[tinvest.Bond](ctx, l.st, ExchangeBond)
	if err != nil {
		return nil, err
	}
	etfs, err := readExchangeOf[tinvest.Etf](ctx, l.st, ExchangeEtf)
	if err != nil {
		return nil, err
	}

	result := make([]ExchangeEntry, 0, len(shares)+len(bonds)+len(etfs))
	for _, s := range shares {
		result = append(result, ExchangeEntry{UID: s.UID, Key: s.AssetUID, Ticker: s.Ticker, Name: s.Name, Kind: ExchangeShare,
			Lot: s.Lot, Currency: s.Currency, Logo: s.Brand.LogoName, Color: s.Brand.LogoBaseColor,
			BuyAvailable: s.BuyAvailableFlag, ForQual: s.ForQualInvestorFlag})
	}
	for _, b := range bonds {
		result = append(result, ExchangeEntry{UID: b.UID, Key: b.AssetUID, Ticker: b.Ticker, Name: b.Name, Kind: ExchangeBond,
			Lot: b.Lot, Currency: b.Currency, Logo: b.Brand.LogoName, Color: b.Brand.LogoBaseColor,
			BuyAvailable: b.BuyAvailableFlag, ForQual: b.ForQualInvestorFlag})
	}
	for _, e := range etfs {
		result = append(result, ExchangeEntry{UID: e.UID, Key: e.AssetUID, Ticker: e.Ticker, Name: e.Name, Kind: ExchangeEtf,
			Lot: e.Lot, Currency: e.Currency, Logo: e.Brand.LogoName, Color: e.Brand.LogoBaseColor,
			BuyAvailable: e.BuyAvailableFlag, ForQual: e.ForQualInvestorFlag})
	}
	for i := range result {
		if !logos[result[i].Logo] {
			result[i].Logo = ""
		}
	}
	return result, nil
}

func readExchangeOf[T any](ctx context.Context, st *store.Store, kind string) ([]T, error) {
	rows, err := st.Exchange(ctx, kind)
	if err != nil {
		return nil, err
	}
	result := make([]T, 0, len(rows))
	for _, row := range rows {
		var item T
		if err := json.Unmarshal(row.Raw, &item); err != nil {
			return nil, fmt.Errorf("unmarshal %s %s: %w", kind, row.UID, err)
		}
		result = append(result, item)
	}
	return result, nil
}
