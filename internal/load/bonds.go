package load

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// readBondCurrencies — валюта номинала каждой облигации книги: ключ позиции → код (RUB, USD, CNY).
// Валюта номинала, не торгов: юаневую ОФЗ можно купить за рубли, номинал всё равно в юанях.
// Сначала справочник биржи по любому инструменту бумаги, потом сохранённая карточка (syncBonds,
// таблица bonds: погашенные и снятые с торгов).
// Ни там, ни там — ключа нет: валюта неизвестна, assemble вернёт ошибку.
func (l *Loader) readBondCurrencies(ctx context.Context, events []ledger.Event, byAsset map[string]string) (map[string]string, error) {
	cards, err := l.st.BondCards(ctx)
	if err != nil {
		return nil, err
	}
	byUID := make(map[string]tinvest.Bond, len(cards))
	for _, c := range cards {
		if c.NotFound {
			continue
		}
		var bond tinvest.Bond
		if err := json.Unmarshal(c.Raw, &bond); err != nil {
			return nil, fmt.Errorf("unmarshal bond %s: %w", c.UID, err)
		}
		byUID[c.UID] = bond
	}

	result := make(map[string]string)
	byKey := uidsByKey(events, byAsset)
	for key, f := range ledger.ByInstrument(events, byAsset) {
		if f.Kind != ledger.InstrumentBond {
			continue
		}
		for _, uid := range byKey[key] {
			code, err := l.directoryNominalCurrency(ctx, uid)
			if err != nil {
				return nil, err
			}
			if code == "" {
				code = byUID[uid].Nominal.Currency
			}
			if code != "" {
				result[key] = strings.ToUpper(code)
				break
			}
		}
	}
	return result, nil
}

// directoryNominalCurrency — валюта номинала облигации uid по справочнику биржи; пусто — её там нет.
func (l *Loader) directoryNominalCurrency(ctx context.Context, uid string) (string, error) {
	item, ok, err := l.st.ExchangeItem(ctx, uid)
	if err != nil || !ok || item.Kind != ExchangeBond {
		return "", err
	}
	entry, err := exchangeEntry(item)
	if err != nil {
		return "", err
	}
	return entry.NominalCurrency, nil
}

// syncBonds запрашивает карточки облигаций книги, валюту номинала которых не дал справочник биржи:
// по инструментам бумаги, пока брокер не найдёт один. Найденная карточка больше не запрашивается;
// инструмент, которого брокер не нашёл, — снова не раньше чем через notFoundRetry.
func (l *Loader) syncBonds(ctx context.Context) error {
	b, err := l.readBook(ctx)
	if err != nil {
		return err
	}
	return l.downloadBondCards(ctx, b, time.Now())
}

// downloadBondCards — запросы карточек для облигаций книги b без валюты номинала, на момент now.
func (l *Loader) downloadBondCards(ctx context.Context, b *book, now time.Time) error {
	rows, err := l.st.BondCards(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(rows))
	for _, row := range rows {
		known[row.UID] = !row.NotFound || now.Sub(row.FetchedAt) < notFoundRetry
	}

	// Бумаги — одновременно, инструменты одной бумаги — по очереди, до первого найденного. Ошибка брокера
	// не останавливает остальные (в результате — первая по порядку бумаг), ошибка marshal — всё.
	byKey := uidsByKey(b.events, b.cur.ByAsset)
	var keys []string
	for key, f := range ledger.ByInstrument(b.events, b.cur.ByAsset) {
		if f.Kind == ledger.InstrumentBond && b.bondCurrencies[key] == "" {
			keys = append(keys, key)
		}
	}
	type result struct {
		cards                       []store.BondCard
		requested, notFound, failed int
		err                         error
	}
	results := make([]result, len(keys))
	g, gctx := errgroup.WithContext(ctx)
	for i, key := range keys {
		g.Go(func() error {
			r := &results[i]
			for _, uid := range byKey[key] {
				if known[uid] {
					continue
				}
				r.requested++
				card, err := l.api().GetBondBy(gctx, tinvest.InstrumentIDUID, "", uid)
				if isNotFound(err) {
					r.cards = append(r.cards, store.BondCard{UID: uid, FetchedAt: now, NotFound: true})
					r.notFound++
					continue
				}
				if err != nil {
					if r.err == nil {
						r.err = fmt.Errorf("bond %s: %w", uid, err)
					}
					r.failed++
					continue
				}
				raw, err := json.Marshal(card)
				if err != nil {
					return fmt.Errorf("marshal bond %s: %w", uid, err)
				}
				r.cards = append(r.cards, store.BondCard{UID: uid, Raw: raw, FetchedAt: now})
				break
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	var saved []store.BondCard
	var firstErr error
	requested, notFound, failed := 0, 0, 0
	for _, r := range results {
		saved = append(saved, r.cards...)
		if firstErr == nil {
			firstErr = r.err
		}
		requested += r.requested
		notFound += r.notFound
		failed += r.failed
	}
	if err := l.st.SaveBondCards(ctx, saved); err != nil {
		return fmt.Errorf("save bonds: %w", err)
	}
	l.logger.Info("bonds synced", "requested", requested, "not_found", notFound, "failed", failed)
	return firstErr
}
