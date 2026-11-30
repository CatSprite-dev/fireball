package load

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Sync обновляет базу у брокера и ничего не возвращает, кроме ошибки. Без клиента брокера — ErrNoToken.
// Ошибка брокера в одной таблице не останавливает остальные. Общая ошибка — если не удалось ничего
// или не удался первый шаг (счета): без него синхронизация не состоялась, даже если шаги без брокера
// (например, логотипы, которых нечего качать) прошли. Если счета не дошли до брокера по сети,
// остальные шаги не запускаются: без сети каждый из них упёрся бы в те же повторы клиента.
// full — пересинхронизировать операции: у каждого счёта скачать все с открытия и заменить в базе
// целиком (удалённые брокером исчезают). Остальные шаги — как обычно.
// Удачная синхронизация записывает своё время (Data.SyncedAt).
func (l *Loader) Sync(ctx context.Context, full bool) error {
	if !l.Connected() {
		return ErrNoToken
	}
	start := time.Now()
	steps := []struct {
		table string
		sync  func(context.Context) error
	}{
		{"accounts", l.syncAccounts},
		{"operations", func(ctx context.Context) error { return l.syncOperations(ctx, full) }},
		{"portfolios", l.syncPortfolios},
		{"instruments", l.syncInstruments},
		{"exchange", l.syncExchange},
		{"bonds", l.syncBonds},
		{"logos", l.syncLogos},
		{"candles", l.syncCandles},
		{"accrued", l.syncAccrued},
	}

	var errs []error
	var accountsErr error
	for i, step := range steps {
		err := step.sync(ctx)
		if i == 0 && IsNetworkError(err) {
			return fmt.Errorf("sync stopped after %s, broker unreachable (%s): %w", step.table, time.Since(start).Round(time.Millisecond), err)
		}
		if err != nil {
			l.logger.Warn("sync failed", "table", step.table, "error", err)
			errs = append(errs, fmt.Errorf("sync %s: %w", step.table, err))
			if i == 0 {
				accountsErr = err
			}
		}
	}
	if len(errs) == len(steps) || accountsErr != nil {
		return errors.Join(errs...)
	}
	if err := l.st.SaveSyncStates(ctx, []store.SyncState{{Source: syncSource, Key: syncKeyLast, SyncedTo: start.UTC().Format(time.RFC3339)}}); err != nil {
		return fmt.Errorf("save sync time: %w", err)
	}
	l.logger.Info("synced", "full", full, "tables", len(steps)-len(errs), "failed", len(errs), "duration", time.Since(start))
	return nil
}

// Время последней удачной синхронизации — в sync_state: источник sync, ключ last, значение RFC 3339.
const (
	syncSource  = "sync"
	syncKeyLast = "last"
)

// readSyncedAt — время начала последней удачной синхронизации; нулевое — её ещё не было.
func (l *Loader) readSyncedAt(ctx context.Context) (time.Time, error) {
	states, err := l.st.SyncStates(ctx, syncSource)
	if err != nil {
		return time.Time{}, err
	}
	for _, st := range states {
		if st.Key == syncKeyLast {
			t, err := time.Parse(time.RFC3339, st.SyncedTo)
			if err != nil {
				return time.Time{}, fmt.Errorf("sync time: %w", err)
			}
			return t, nil
		}
	}
	return time.Time{}, nil
}

// IsNetworkError — запрос не дошёл до брокера: нет соединения, DNS, таймаут. Ответ брокера
// с HTTP-статусом (tinvest.APIError) — не сетевая ошибка.
func IsNetworkError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *tinvest.APIError
	if errors.As(err, &apiErr) {
		return false
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

// isNotFound — брокер ответил, что инструмента нет (код T-Invest 50002).
func isNotFound(err error) bool {
	var apiErr *tinvest.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "50002" || strings.Contains(strings.ToLower(apiErr.Message), "not found")
}
