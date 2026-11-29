package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CatSprite-dev/fireball/v2/internal/convert"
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
	UID           string
	Key           string // ключ позиции, как в книге: assetUid
	Ticker        string
	Name          string
	Kind          string // ExchangeShare, ExchangeBond, ExchangeEtf
	Lot           int
	Currency      string
	Logo          string // имя файла логотипа в базе; пусто — логотипа нет или он ещё не скачан
	Color         string
	BuyAvailable  bool // брокер даёт купить
	SellAvailable bool // брокер даёт продать
	ForQual       bool // только для квалифицированных инвесторов

	// У облигаций — номинал и НКД одной бумаги в валюте номинала (бывает не валютой торгов:
	// облигация за рубли с номиналом в юанях) на день скачивания справочника; у остальных — пусто.
	Nominal         decimal.Decimal
	NominalCurrency string
	Aci             decimal.Decimal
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
	var result []ExchangeEntry
	for _, kind := range []string{ExchangeShare, ExchangeBond, ExchangeEtf} {
		items, err := l.st.Exchange(ctx, kind)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			entry, err := exchangeEntry(item)
			if err != nil {
				return nil, err
			}
			if !logos[entry.Logo] {
				entry.Logo = ""
			}
			result = append(result, entry)
		}
	}
	return result, nil
}

// exchangeEntry разбирает запись справочника биржи по её виду.
func exchangeEntry(item store.ExchangeItem) (ExchangeEntry, error) {
	switch item.Kind {
	case ExchangeShare:
		var s tinvest.Share
		if err := json.Unmarshal(item.Raw, &s); err != nil {
			return ExchangeEntry{}, fmt.Errorf("unmarshal share %s: %w", item.UID, err)
		}
		return ExchangeEntry{UID: s.UID, Key: s.AssetUID, Ticker: s.Ticker, Name: s.Name, Kind: ExchangeShare,
			Lot: s.Lot, Currency: s.Currency, Logo: s.Brand.LogoName, Color: s.Brand.LogoBaseColor,
			BuyAvailable: s.BuyAvailableFlag, SellAvailable: s.SellAvailableFlag, ForQual: s.ForQualInvestorFlag}, nil
	case ExchangeBond:
		var b tinvest.Bond
		if err := json.Unmarshal(item.Raw, &b); err != nil {
			return ExchangeEntry{}, fmt.Errorf("unmarshal bond %s: %w", item.UID, err)
		}
		nominal, err := moneyOrZero(b.Nominal)
		if err != nil {
			return ExchangeEntry{}, fmt.Errorf("bond %s nominal: %w", b.UID, err)
		}
		aci, err := moneyOrZero(b.AciValue)
		if err != nil {
			return ExchangeEntry{}, fmt.Errorf("bond %s aci: %w", b.UID, err)
		}
		return ExchangeEntry{UID: b.UID, Key: b.AssetUID, Ticker: b.Ticker, Name: b.Name, Kind: ExchangeBond,
			Lot: b.Lot, Currency: b.Currency, Logo: b.Brand.LogoName, Color: b.Brand.LogoBaseColor,
			BuyAvailable: b.BuyAvailableFlag, SellAvailable: b.SellAvailableFlag, ForQual: b.ForQualInvestorFlag,
			Nominal: nominal, NominalCurrency: b.Nominal.Currency, Aci: aci}, nil
	case ExchangeEtf:
		var e tinvest.Etf
		if err := json.Unmarshal(item.Raw, &e); err != nil {
			return ExchangeEntry{}, fmt.Errorf("unmarshal etf %s: %w", item.UID, err)
		}
		return ExchangeEntry{UID: e.UID, Key: e.AssetUID, Ticker: e.Ticker, Name: e.Name, Kind: ExchangeEtf,
			Lot: e.Lot, Currency: e.Currency, Logo: e.Brand.LogoName, Color: e.Brand.LogoBaseColor,
			BuyAvailable: e.BuyAvailableFlag, SellAvailable: e.SellAvailableFlag, ForQual: e.ForQualInvestorFlag}, nil
	}
	return ExchangeEntry{}, fmt.Errorf("exchange %s: unknown kind %q", item.UID, item.Kind)
}

// moneyOrZero — сумма брокера числом; пустая (брокер поле не прислал, у части облигаций нет НКД) — 0.
func moneyOrZero(m tinvest.MoneyValue) (decimal.Decimal, error) {
	if m.Units == "" && m.Nano == 0 {
		return decimal.Zero, nil
	}
	return convert.ToDecimal(m.Units, m.Nano)
}
