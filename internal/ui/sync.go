package ui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// Итог синхронизации с брокером.
const (
	SyncOK              = "ok"
	SyncAccountsChanged = "accounts_changed"
	SyncOffline         = "offline"      // нет связи с брокером
	SyncCertificate     = "certificate"  // сертификат сервера брокера не прошёл проверку
	SyncUnauthorized    = "unauthorized" // брокер не принял токен (401 или 403)
	SyncError           = "error"        // другая ошибка
)

// syncResult — итог последней синхронизации в этом запуске: Result — один из Sync*, пусто — ещё не было.
type syncResult struct {
	Result string
	Error  string
}

// SyncStatus — состояние синхронизации для окна. При смене набора счетов данные скрываются.
type SyncStatus struct {
	Running  bool   `json:"running"`  // обновление идёт
	Step     string `json:"step"`     // шаг идущего обновления: load.StepAccounts … load.StepRead; пусто — не идёт
	Result   string `json:"result"`   // итог последней синхронизации в этом запуске: ok, offline, certificate, unauthorized, accounts_changed, error; пусто — ещё не было
	Error    string `json:"error"`    // для error — кратко, первая строка ошибки
	SyncedAt string `json:"syncedAt"` // начало последней удачной синхронизации, RFC 3339; пусто — её ещё не было
	// Unsupported — операции, которые Fireball не умеет считать, по типам. Не пусто — данных у окна нет,
	// расчёты остановлены, пока следующий удачный Read не снимет список.
	Unsupported []UnsupportedType `json:"unsupported"`
}

// SyncStatus — состояние синхронизации. При каждой смене окно получает EventSyncStatus.
func (s *PortfolioService) SyncStatus() SyncStatus {
	s.statusMu.Lock()
	st, step, unsupported := s.status, s.step, s.unsupported
	s.statusMu.Unlock()
	result := SyncStatus{Running: s.syncing.Load(), Step: step, Result: st.Result, Error: st.Error, Unsupported: unsupported}
	if d := s.data.Load(); d != nil && !d.SyncedAt.IsZero() {
		result.SyncedAt = d.SyncedAt.Format(time.RFC3339)
	}
	return result
}

// Refresh запускает обновление в фоне: Sync → Read → data:updated. Если обновление уже идёт или брокер
// не подключён — ничего не делает и возвращает false.
func (s *PortfolioService) Refresh() bool { return s.begin(false) }

// ResyncAll — то же, но всё скачивается заново, как при первом запуске (load.Resync): во временную базу,
// которая подменяет рабочую, только если прошли все шаги. Потом докачивается то, чего не хватает целям
// Пропорций. Не удалось — рабочая база прежняя, данные из неё.
func (s *PortfolioService) ResyncAll() bool { return s.begin(true) }

// begin занимает обновление и запускает его в фоне; false — оно уже идёт или брокер не подключён.
func (s *PortfolioService) begin(resync bool) bool {
	if !s.work.TryRLock() {
		return false
	}
	if s.accountsChanged.Load() || !s.source.Connected() || !s.syncing.CompareAndSwap(false, true) {
		s.work.RUnlock()
		return false
	}
	s.statusChanged()
	go func() {
		defer s.work.RUnlock()
		s.run(s.background(), resync)
	}()
	return true
}

// refresh — обновление в этой горутине: если другое уже идёт, ничего не делает (а again, если поднят,
// подхватит то обновление по окончании).
func (s *PortfolioService) refresh(ctx context.Context) {
	if s.accountsChanged.Load() || !s.syncing.CompareAndSwap(false, true) {
		return
	}
	s.statusChanged()
	s.run(ctx, false)
}

// run — занятое обновление: синхронизация (при resync — полная перекачка) и новые данные. Если
// синхронизация не удалась, данные собираются из того, что есть в базе; если собрать не удалось —
// остаются старые (кроме операций, которые не посчитать: см. publish).
// Пока шло обновление, могли измениться цели (again) — тогда сразу ещё одно, обычное.
func (s *PortfolioService) run(ctx context.Context, resync bool) {
	for {
		s.again.Store(false)
		err := s.sync(ctx, resync)
		if err != nil {
			s.logger.Warn("sync failed, using stored data", "resync", resync, "error", err)
		}
		result := classify(err)
		s.setStep(load.StepRead)
		if errors.Is(err, load.ErrAccountsChanged) {
			s.publishing.Lock()
			s.accountsChanged.Store(true)
			s.data.Store(nil)
			s.setUnsupported(nil)
			s.publishing.Unlock()
			s.again.Store(false)
			result = syncResult{Result: SyncAccountsChanged}
		} else if readErr := s.publish(ctx); readErr != nil {
			s.logger.Error("read failed", "error", readErr)
			var unsupported *load.UnsupportedError
			if result.Result == SyncOK && !errors.As(readErr, &unsupported) {
				result = syncResult{Result: SyncError, Error: "Не удалось собрать данные портфеля"}
			}
		}
		s.statusMu.Lock()
		s.status = result
		s.statusMu.Unlock()
		resync = false
		if s.accountsChanged.Load() || !s.again.Load() {
			break
		}
	}
	s.statusMu.Lock()
	s.step = ""
	s.statusMu.Unlock()
	s.syncing.Store(false)
	s.statusChanged()
	// again мог подняться между проверкой и освобождением: тогда обновление ещё одно.
	if s.again.Load() {
		s.refresh(ctx)
	}
}

// sync — обычная синхронизация или, при resync, полная перекачка. После удачной перекачки докачивается
// то, чего не хватает целям Пропорций: во временной базе целей не было. Её ошибка перекачку не отменяет.
func (s *PortfolioService) sync(ctx context.Context, resync bool) error {
	if !resync {
		_, err := s.source.Sync(ctx, s.setStep)
		return err
	}
	if err := s.source.Resync(ctx, s.setStep); err != nil {
		return err
	}
	s.setStep(load.StepTargets)
	s.syncTargets(ctx)
	return nil
}

func (s *PortfolioService) syncTargets(ctx context.Context) {
	accounts, err := s.source.TargetAccounts(ctx)
	if err != nil {
		s.logger.Warn("targets sync skipped, accounts with targets not read", "error", err)
	}
	for _, accountID := range accounts {
		if err := s.source.SyncTargets(ctx, accountID); err != nil {
			s.logger.Warn("targets sync failed, using stored data", "error", err)
		}
	}
}

// setStep запоминает шаг идущего обновления; окно узнаёт о нём, только если шаг сменился.
func (s *PortfolioService) setStep(name string) {
	s.statusMu.Lock()
	changed := s.step != name
	s.step = name
	s.statusMu.Unlock()
	if changed {
		s.statusChanged()
	}
}

// classify — итог синхронизации по её ошибке: токен не принят — по тому же правилу, что в SetToken.
func classify(err error) syncResult {
	switch {
	case err == nil:
		return syncResult{Result: SyncOK}
	case load.IsUnauthorized(err):
		return syncResult{Result: SyncUnauthorized}
	case load.IsCertificateError(err):
		return syncResult{Result: SyncCertificate}
	case load.IsNetworkError(err):
		return syncResult{Result: SyncOffline}
	}
	text, _, _ := strings.Cut(err.Error(), "\n")
	return syncResult{Result: SyncError, Error: text}
}
