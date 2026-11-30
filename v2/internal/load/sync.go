package load

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Sync обновляет базу у брокера и ничего не возвращает, кроме ошибки. Без клиента брокера — ErrNoToken.
// Ошибка брокера в одной таблице не останавливает остальные; общая ошибка — только если не удалось ничего.
// Если первый шаг (счета) не дошёл до брокера по сети, остальные шаги не запускаются:
// без сети каждый из них упёрся бы в те же повторы клиента.
func (l *Loader) Sync(ctx context.Context) error {
	if !l.Connected() {
		return ErrNoToken
	}
	start := time.Now()
	steps := []struct {
		table string
		sync  func(context.Context) error
	}{
		{"accounts", l.syncAccounts},
		{"operations", l.syncOperations},
		{"portfolios", l.syncPortfolios},
		{"instruments", l.syncInstruments},
		{"exchange", l.syncExchange},
		{"bonds", l.syncBonds},
		{"logos", l.syncLogos},
		{"candles", l.syncCandles},
		{"accrued", l.syncAccrued},
	}

	var errs []error
	for i, step := range steps {
		err := step.sync(ctx)
		if i == 0 && IsNetworkError(err) {
			return fmt.Errorf("sync stopped after %s, broker unreachable (%s): %w", step.table, time.Since(start).Round(time.Millisecond), err)
		}
		if err != nil {
			l.logger.Warn("sync failed", "table", step.table, "error", err)
			errs = append(errs, fmt.Errorf("sync %s: %w", step.table, err))
		}
	}
	if len(errs) == len(steps) {
		return errors.Join(errs...)
	}
	l.logger.Info("synced", "tables", len(steps)-len(errs), "failed", len(errs), "duration", time.Since(start))
	return nil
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
