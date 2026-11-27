package load

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/ledger"
	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// accruedOverlap — сколько последних сохранённых дней НКД скачивать заново: брокер может их уточнить.
const accruedOverlap = 7

// syncAccrued докачивает НКД и номинал облигаций (всех их инструментов, как при чтении):
// с последнего сохранённого дня минус accruedOverlap дней, а если данных нет — с первой операции
// по бумаге (на день раньше: запас на случай, если метка времени записи раньше начала дня).
func (l *Loader) syncAccrued(ctx context.Context) error {
	events, cur, err := l.storedEvents(ctx)
	if err != nil {
		return err
	}
	firstUse := make(map[string]time.Time)
	for _, e := range events {
		if e.InstrumentUID == "" {
			continue
		}
		if was, ok := firstUse[e.InstrumentUID]; !ok || e.Date.Before(was) {
			firstUse[e.InstrumentUID] = e.Date
		}
	}

	now := time.Now()
	var firstErr error
	requested, saved, notFound, failed := 0, 0, 0, 0
	byKey := uidsByKey(events, cur.ByAsset)
	for key, f := range ledger.ByInstrument(events, cur.ByAsset) {
		if f.Kind != ledger.InstrumentBond {
			continue
		}
		var first time.Time
		for _, uid := range byKey[key] {
			if d, ok := firstUse[uid]; ok && (first.IsZero() || d.Before(first)) {
				first = d
			}
		}
		for _, uid := range byKey[key] {
			from := series.Day(first).AddDate(0, 0, -1)
			if last, ok, err := l.st.LastAccruedDay(ctx, uid); err != nil {
				return err
			} else if ok {
				day, err := time.Parse(time.DateOnly, last)
				if err != nil {
					return fmt.Errorf("accrued %s: last day: %w", uid, err)
				}
				from = day.AddDate(0, 0, -accruedOverlap)
			}

			requested++
			list, err := l.client.GetAccruedInterests(ctx, uid, from, now)
			if isNotFound(err) {
				notFound++
				continue
			}
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("accrued %s: %w", uid, err)
				}
				failed++
				continue
			}
			rows := make([]store.Accrued, 0, len(list))
			for _, a := range list {
				raw, err := json.Marshal(a)
				if err != nil {
					return fmt.Errorf("marshal accrued %s: %w", uid, err)
				}
				rows = append(rows, store.Accrued{UID: uid, Day: series.Day(a.Date).Format(time.DateOnly), Raw: raw})
			}
			if err := l.st.SaveAccrued(ctx, rows); err != nil {
				return fmt.Errorf("save accrued %s: %w", uid, err)
			}
			saved += len(rows)
		}
	}
	l.logger.Info("accrued synced", "instruments", requested, "saved", saved, "not_found", notFound, "failed", failed)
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
