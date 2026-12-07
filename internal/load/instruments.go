package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Виды записей в таблице instruments.
const (
	kindCurrency   = "currency"
	kindIndicative = "indicative"
	kindInstrument = "instrument"
)

// notFoundRetry — как часто снова спрашивать брокера об инструменте, которого он не нашёл.
const notFoundRetry = 30 * 24 * time.Hour

// syncInstruments обновляет справочник валют и индикативы целиком и докачивает инструменты из операций,
// которых ещё нет в базе. Инструмент, которого брокер не нашёл, записывается с NotFound
// и запрашивается снова не раньше чем через notFoundRetry.
func (l *Loader) syncInstruments(ctx context.Context) error {
	now := time.Now()
	var errs []error

	currencies, err := l.api().GetCurrencies(ctx, tinvest.InstrumentStatusAll)
	if err != nil {
		errs = append(errs, fmt.Errorf("currencies: %w", err))
	} else if err := saveInstrumentsOf(ctx, l.st, kindCurrency, currencies, func(c tinvest.Currency) string { return c.UID }, now); err != nil {
		return err
	}

	indicatives, err := l.api().GetIndicatives(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("indicatives: %w", err))
	} else if err := saveInstrumentsOf(ctx, l.st, kindIndicative, indicatives, func(i tinvest.Indicative) string { return i.UID }, now); err != nil {
		return err
	}

	missing, err := l.missingInstruments(ctx, now)
	if err != nil {
		return err
	}
	// Инструменты — одновременно. Ошибка брокера не останавливает остальные (в errs — первая по порядку
	// missing), ошибка marshal — всё.
	type result struct {
		row *store.Instrument
		err error
	}
	results := make([]result, len(missing))
	g, gctx := errgroup.WithContext(ctx)
	for i, uid := range missing {
		g.Go(func() error {
			inst, err := l.api().GetInstrumentBy(gctx, tinvest.InstrumentIDUID, "", uid)
			if isNotFound(err) {
				results[i].row = &store.Instrument{UID: uid, Kind: kindInstrument, FetchedAt: now, NotFound: true}
				return nil
			}
			if err != nil {
				results[i].err = fmt.Errorf("instrument %s: %w", uid, err)
				return nil
			}
			raw, err := json.Marshal(inst)
			if err != nil {
				return fmt.Errorf("marshal instrument %s: %w", uid, err)
			}
			results[i].row = &store.Instrument{UID: uid, Kind: kindInstrument, Raw: raw, FetchedAt: now}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	var rows []store.Instrument
	notFound, failed := 0, 0
	for _, r := range results {
		if r.err != nil {
			if failed == 0 {
				errs = append(errs, r.err)
			}
			failed++
			continue
		}
		if r.row.NotFound {
			notFound++
		}
		rows = append(rows, *r.row)
	}
	if err := l.st.SaveInstruments(ctx, rows); err != nil {
		return fmt.Errorf("save instruments: %w", err)
	}
	l.logger.Info("instruments synced", "currencies", len(currencies), "indicatives", len(indicatives),
		"requested", len(missing), "not_found", notFound, "failed", failed)
	return errors.Join(errs...)
}

// saveInstrumentsOf записывает справочник целиком под видом kind.
func saveInstrumentsOf[T any](ctx context.Context, st *store.Store, kind string, list []T, uid func(T) string, now time.Time) error {
	rows := make([]store.Instrument, 0, len(list))
	for _, item := range list {
		raw, err := json.Marshal(item)
		if err != nil {
			return fmt.Errorf("marshal %s %s: %w", kind, uid(item), err)
		}
		rows = append(rows, store.Instrument{UID: uid(item), Kind: kind, Raw: raw, FetchedAt: now})
	}
	if err := st.SaveInstruments(ctx, rows); err != nil {
		return fmt.Errorf("save %s: %w", kind, err)
	}
	return nil
}

// missingInstruments — uid из операций в базе (и их дочерних операций), которых нет в справочнике:
// ни среди валют, ни среди индикативов, ни среди инструментов. Не найденные брокером — если пора спросить снова.
func (l *Loader) missingInstruments(ctx context.Context, now time.Time) ([]string, error) {
	known := make(map[string]bool)
	for _, kind := range []string{kindCurrency, kindIndicative, kindInstrument} {
		rows, err := l.st.Instruments(ctx, kind)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			known[row.UID] = !row.NotFound || now.Sub(row.FetchedAt) < notFoundRetry
		}
	}

	ops, err := l.readAllOperations(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var missing []string
	add := func(uid string) {
		if uid != "" && !known[uid] && !seen[uid] {
			seen[uid] = true
			missing = append(missing, uid)
		}
	}
	for _, op := range ops {
		add(op.InstrumentUID)
		for _, child := range op.ChildOperations {
			add(child.InstrumentUID)
		}
	}
	slices.Sort(missing)
	return missing, nil
}

// readCurrencies читает справочник валют из базы.
func (l *Loader) readCurrencies(ctx context.Context) ([]tinvest.Currency, error) {
	return readInstrumentsOf[tinvest.Currency](ctx, l.st, kindCurrency)
}

// readIndicatives читает индикативы из базы.
func (l *Loader) readIndicatives(ctx context.Context) ([]tinvest.Indicative, error) {
	return readInstrumentsOf[tinvest.Indicative](ctx, l.st, kindIndicative)
}

// readInstruments читает инструменты из операций: uid → инструмент. Не найденные брокером не попадают.
func (l *Loader) readInstruments(ctx context.Context) (map[string]tinvest.Instrument, error) {
	list, err := readInstrumentsOf[tinvest.Instrument](ctx, l.st, kindInstrument)
	if err != nil {
		return nil, err
	}
	result := make(map[string]tinvest.Instrument, len(list))
	for _, inst := range list {
		result[inst.UID] = inst
	}
	return result, nil
}

func readInstrumentsOf[T any](ctx context.Context, st *store.Store, kind string) ([]T, error) {
	rows, err := st.Instruments(ctx, kind)
	if err != nil {
		return nil, err
	}
	result := make([]T, 0, len(rows))
	for _, row := range rows {
		if row.NotFound {
			continue
		}
		var item T
		if err := json.Unmarshal(row.Raw, &item); err != nil {
			return nil, fmt.Errorf("unmarshal %s %s: %w", kind, row.UID, err)
		}
		result = append(result, item)
	}
	return result, nil
}

// readIndexUIDs — uid индексов IndexTickers по индикативам из базы: тикер → uid.
func (l *Loader) readIndexUIDs(ctx context.Context) (map[string]string, error) {
	indicatives, err := l.readIndicatives(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(IndexTickers))
	for _, ticker := range IndexTickers {
		if uid := indexUID(indicatives, ticker); uid != "" {
			result[ticker] = uid
		}
	}
	return result, nil
}

// indexUID — uid индикатива с тикером ticker; пусто, если такого нет.
func indexUID(indicatives []tinvest.Indicative, ticker string) string {
	var uid string
	for _, ind := range indicatives {
		if ind.Ticker == ticker {
			uid = ind.UID
		}
	}
	return uid
}
