package load

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// accruedOverlap — сколько последних сохранённых дней НКД скачивать заново: брокер может их уточнить.
const accruedOverlap = 7

// syncAccrued докачивает НКД и номинал облигаций (book.bondUIDs — все инструменты каждой бумаги):
// с последнего сохранённого дня минус accruedOverlap дней, а если данных нет — с первой операции
// по бумаге (на день раньше: запас на случай, если метка времени записи раньше начала дня).
func (l *Loader) syncAccrued(ctx context.Context) error {
	b, err := l.readBook(ctx)
	if err != nil {
		return err
	}
	bonds := b.bondUIDs()
	uids := make([]string, 0, len(bonds))
	for uid := range bonds {
		uids = append(uids, uid)
	}
	slices.Sort(uids)

	// Облигации качаются одновременно; ошибка брокера по одной не останавливает остальные (в результате —
	// первая по порядку uid), ошибка базы или marshal останавливает всё.
	now := time.Now()
	type result struct {
		saved    int
		notFound bool
		err      error
	}
	results := make([]result, len(uids))
	g, gctx := errgroup.WithContext(ctx)
	for i, uid := range uids {
		g.Go(func() error {
			from := bonds[uid].AddDate(0, 0, -1)
			if last, ok, err := l.st.LastAccruedDay(gctx, uid); err != nil {
				return err
			} else if ok {
				day, err := time.Parse(time.DateOnly, last)
				if err != nil {
					return fmt.Errorf("accrued %s: last day: %w", uid, err)
				}
				from = day.AddDate(0, 0, -accruedOverlap)
			}

			list, err := l.api().GetAccruedInterests(gctx, uid, from, now)
			if isNotFound(err) {
				results[i].notFound = true
				return nil
			}
			if err != nil {
				results[i].err = fmt.Errorf("accrued %s: %w", uid, err)
				return nil
			}
			rows := make([]store.Accrued, 0, len(list))
			for _, a := range list {
				raw, err := json.Marshal(a)
				if err != nil {
					return fmt.Errorf("marshal accrued %s: %w", uid, err)
				}
				rows = append(rows, store.Accrued{UID: uid, Day: series.Day(a.Date).Format(time.DateOnly), Raw: raw})
			}
			if err := l.st.SaveAccrued(gctx, rows); err != nil {
				return fmt.Errorf("save accrued %s: %w", uid, err)
			}
			results[i].saved = len(rows)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	var firstErr error
	saved, notFound, failed := 0, 0, 0
	for _, r := range results {
		switch {
		case r.err != nil:
			if firstErr == nil {
				firstErr = r.err
			}
			failed++
		case r.notFound:
			notFound++
		}
		saved += r.saved
	}
	l.logger.Info("accrued synced", "instruments", len(uids), "saved", saved, "not_found", notFound, "failed", failed)
	return firstErr
}

// readAccrued читает НКД и номинал инструмента uid с дня from по день to из базы.
func (l *Loader) readAccrued(ctx context.Context, uid string, from, to time.Time) ([]tinvest.AccruedInterest, error) {
	rows, err := l.st.Accrued(ctx, uid, series.Day(from).Format(time.DateOnly), series.Day(to).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	list := make([]tinvest.AccruedInterest, 0, len(rows))
	for _, row := range rows {
		var a tinvest.AccruedInterest
		if err := json.Unmarshal(row.Raw, &a); err != nil {
			return nil, fmt.Errorf("unmarshal accrued %s %s: %w", uid, row.Day, err)
		}
		list = append(list, a)
	}
	return list, nil
}
