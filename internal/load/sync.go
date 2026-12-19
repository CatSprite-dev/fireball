package load

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// Sync обновляет базу у брокера. Без клиента брокера — ErrNoToken.
// Ошибка брокера в одной таблице не останавливает остальные. Общая ошибка err — если не удалось ничего
// или не удался первый шаг (счета): без него синхронизация не состоялась, даже если шаги без брокера
// (например, логотипы, которых нечего качать) прошли. Если счета не дошли до брокера по сети,
// остальные шаги не запускаются: без сети каждый из них упёрся бы в те же повторы клиента.
// SyncReport — ошибки всех шагов, которые не прошли, и при err == nil: считать ли синхронизацию с ними
// удачной, решает вызывающий (обычное обновление — да, Resync — нет).
// На пустой базе (первый запуск, Resync) каждый шаг скачивает всё.
// Синхронизация без общей ошибки записывает своё время (Data.SyncedAt).
// step (может быть nil) вызывается перед каждым шагом с его именем (StepAccounts … StepAccrued).
func (l *Loader) Sync(ctx context.Context, step func(name string)) (SyncReport, error) {
	if !l.Connected() {
		return SyncReport{}, ErrNoToken
	}
	start := time.Now()
	steps := []struct {
		table string
		sync  func(context.Context) error
	}{
		{StepAccounts, l.syncAccounts},
		{StepOperations, l.syncOperations},
		{StepPortfolios, l.syncPortfolios},
		{StepInstruments, l.syncInstruments},
		{StepExchange, l.syncExchange},
		{StepBonds, l.syncBonds},
		{StepLogos, l.syncLogos},
		{StepCandles, l.syncCandles},
		{StepAccrued, l.syncAccrued},
	}

	var report SyncReport
	var accountsErr error
	for i, s := range steps {
		if step != nil {
			step(s.table)
		}
		err := s.sync(ctx)
		if errors.Is(err, ErrAccountsChanged) {
			return SyncReport{Failed: []error{err}}, err
		}
		if i == 0 && (IsNetworkError(err) || IsCertificateError(err)) {
			err = fmt.Errorf("sync stopped after %s, broker unreachable (%s): %w", s.table, time.Since(start).Round(time.Millisecond), err)
			return SyncReport{Failed: []error{err}}, err
		}
		if err != nil {
			l.logger.Warn("sync failed", "table", s.table, "error", err)
			report.Failed = append(report.Failed, fmt.Errorf("sync %s: %w", s.table, err))
			if i == 0 {
				accountsErr = err
			}
		}
	}
	if len(report.Failed) == len(steps) || accountsErr != nil {
		return report, errors.Join(report.Failed...)
	}
	if err := l.st.SaveSyncStates(ctx, []store.SyncState{{Source: syncSource, Key: syncKeyLast, SyncedTo: start.UTC().Format(time.RFC3339)}}); err != nil {
		return report, fmt.Errorf("save sync time: %w", err)
	}
	l.logger.Info("synced", "tables", len(steps)-len(report.Failed), "failed", len(report.Failed), "duration", time.Since(start))
	return report, nil
}

// Имена шагов для step в Sync и Resync: шаги Sync по порядку; StepTargets — докачка для целей после Resync,
// StepRead — сборка данных из базы (их вызывает тот, кто запускает эти шаги).
const (
	StepAccounts    = "accounts"
	StepOperations  = "operations"
	StepPortfolios  = "portfolios"
	StepInstruments = "instruments"
	StepExchange    = "exchange"
	StepBonds       = "bonds"
	StepLogos       = "logos"
	StepCandles     = "candles"
	StepAccrued     = "accrued"
	StepTargets     = "targets"
	StepRead        = "read"
)

// SyncReport — итог Sync по шагам.
type SyncReport struct {
	Failed []error // ошибки шагов, которые не прошли, по порядку шагов; пусто — прошли все
}

// Resync скачивает у брокера всё заново, как при первом запуске, во временную базу рядом с рабочей
// (store.OpenTemp); рабочая тем временем не меняется. Удачно — только если прошли все шаги Sync:
// тогда брокерские таблицы рабочей базы одной транзакцией заменяются скачанным, цели Пропорций остаются.
// Ошибка — рабочая база прежняя. Временная база удаляется в любом случае.
// Свечи и логотипы бумаг, которые есть только в целях, Resync не скачивает: целей во временной базе
// нет. Их докачивает SyncTargets после Resync для каждого счёта из TargetAccounts.
// step (может быть nil) — как в Sync: перед каждым шагом скачивания во временную базу.
func (l *Loader) Resync(ctx context.Context, step func(name string)) error {
	return l.resync(ctx, step, l.api(), nil, nil)
}

func (l *Loader) resync(ctx context.Context, step func(string), client *tinvest.Client, expected []string, save func() (func() error, error)) error {
	if client == nil {
		return ErrNoToken
	}
	start := time.Now()
	tmp, err := l.st.OpenTemp(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := l.st.RemoveTemp(); removeErr != nil {
			// После COMMIT ошибка очистки не должна отменить смену клиента.
			l.logger.Warn("temp db not removed", "error", removeErr)
		}
	}()

	fresh := New(tmp, l.base, l.logger)
	fresh.client.Store(client)
	report, syncErr := fresh.Sync(ctx, step)
	if expected != nil && syncErr == nil && len(report.Failed) == 0 {
		accounts, err := fresh.readAccounts(ctx)
		if err != nil {
			syncErr = err
		} else if !slices.Equal(expected, accountIDs(accounts)) {
			syncErr = ErrAccountsChanged
		} else {
			// До замены проверяем и сборку портфеля по новой истории.
			_, syncErr = fresh.Read(ctx)
		}
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp db: %w", err)
	}
	if syncErr != nil {
		return syncErr
	}
	if len(report.Failed) > 0 {
		return errors.Join(report.Failed...)
	}
	if err := l.st.ReplaceFromTempForToken(ctx, save); err != nil {
		return err
	}
	l.logger.Info("resynced", "duration", time.Since(start))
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
// с HTTP-статусом (tinvest.APIError) и непроверенный сертификат (IsCertificateError) — не сетевая ошибка.
func IsNetworkError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *tinvest.APIError
	if errors.As(err, &apiErr) || IsCertificateError(err) {
		return false
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

// IsCertificateError — сертификат сервера брокера не прошёл проверку.
func IsCertificateError(err error) bool { return tinvest.IsCertificateError(err) }

// IsUnauthorized — брокер не принял токен (HTTP 401 или 403).
func IsUnauthorized(err error) bool {
	var apiErr *tinvest.APIError
	return errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden)
}

// isNotFound — брокер ответил, что инструмента нет (код T-Invest 50002).
func isNotFound(err error) bool {
	var apiErr *tinvest.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "50002" || strings.Contains(strings.ToLower(apiErr.Message), "not found")
}
