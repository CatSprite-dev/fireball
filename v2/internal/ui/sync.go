package ui

import (
	"context"
	"strings"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// Итог синхронизации с брокером.
const (
	SyncOK           = "ok"
	SyncOffline      = "offline"      // нет связи с брокером
	SyncUnauthorized = "unauthorized" // брокер не принял токен (401 или 403)
	SyncError        = "error"        // другая ошибка
)

// syncResult — итог последней синхронизации в этом запуске: Result — один из Sync*, пусто — ещё не было.
type syncResult struct {
	Result string
	Error  string
}

// SyncStatus — состояние синхронизации для окна. Данные из базы показываются при любом итоге.
type SyncStatus struct {
	Running  bool   `json:"running"`  // обновление идёт
	Result   string `json:"result"`   // итог последней синхронизации в этом запуске: ok, offline, unauthorized, error; пусто — ещё не было
	Error    string `json:"error"`    // для error — кратко, первая строка ошибки
	SyncedAt string `json:"syncedAt"` // начало последней удачной синхронизации, RFC 3339; пусто — её ещё не было
}

// SyncStatus — состояние синхронизации. При каждой смене окно получает EventSyncStatus.
func (s *PortfolioService) SyncStatus() SyncStatus {
	s.statusMu.Lock()
	st := s.status
	s.statusMu.Unlock()
	result := SyncStatus{Running: s.syncing.Load(), Result: st.Result, Error: st.Error}
	if d := s.data.Load(); d != nil && !d.SyncedAt.IsZero() {
		result.SyncedAt = d.SyncedAt.Format(time.RFC3339)
	}
	return result
}

// Refresh запускает обновление в фоне: Sync → Read → data:updated. Если обновление уже идёт или брокер
// не подключён — ничего не делает и возвращает false.
func (s *PortfolioService) Refresh() bool { return s.begin(false) }

// ResyncAll — то же с полной перекачкой операций всех счетов (load.Sync с full): удалённые брокером
// операции исчезают. Свечи, НКД, справочники, логотипы и цели не перекачиваются.
func (s *PortfolioService) ResyncAll() bool { return s.begin(true) }

// begin занимает обновление и запускает его в фоне; false — оно уже идёт или брокер не подключён.
func (s *PortfolioService) begin(full bool) bool {
	if !s.source.Connected() || !s.syncing.CompareAndSwap(false, true) {
		return false
	}
	s.statusChanged()
	go s.run(s.background(), full)
	return true
}

// refresh — обновление в этой горутине: если другое уже идёт, ничего не делает (а again, если поднят,
// подхватит то обновление по окончании).
func (s *PortfolioService) refresh(ctx context.Context, full bool) {
	if !s.syncing.CompareAndSwap(false, true) {
		return
	}
	s.statusChanged()
	s.run(ctx, full)
}

// run — занятое обновление: синхронизация и новые данные. Если синхронизация не удалась, данные
// собираются из того, что есть в базе; если собрать не удалось — остаются старые. Пока шло обновление,
// мог прийти новый токен (again) — тогда сразу ещё одно.
func (s *PortfolioService) run(ctx context.Context, full bool) {
	for {
		s.again.Store(false)
		err := s.source.Sync(ctx, full)
		if err != nil {
			s.logger.Warn("sync failed, using stored data", "error", err)
		}
		if err := s.publish(ctx); err != nil {
			s.logger.Error("read failed, keeping previous data", "error", err)
		}
		s.statusMu.Lock()
		s.status = classify(err)
		s.statusMu.Unlock()
		full = false
		if !s.again.Load() {
			break
		}
	}
	s.syncing.Store(false)
	s.statusChanged()
	// again мог подняться между проверкой и освобождением: тогда обновление ещё одно.
	if s.again.Load() {
		s.refresh(ctx, false)
	}
}

// classify — итог синхронизации по её ошибке: токен не принят — по тому же правилу, что в SetToken.
func classify(err error) syncResult {
	switch {
	case err == nil:
		return syncResult{Result: SyncOK}
	case isUnauthorized(err):
		return syncResult{Result: SyncUnauthorized}
	case load.IsNetworkError(err):
		return syncResult{Result: SyncOffline}
	}
	text, _, _ := strings.Cut(err.Error(), "\n")
	return syncResult{Result: SyncError, Error: text}
}
