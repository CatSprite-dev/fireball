package ui

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// ErrNotReady — снимка данных ещё нет. Окно до первого снимка методы данных не вызывает (см. Ready),
// ошибка — страховка на случай, если вызов всё же пришёл раньше времени.
var ErrNotReady = errors.New("data not ready")

// EventDataUpdated — событие для окна: собран новый снимок, данные надо запросить заново.
const EventDataUpdated = "data:updated"

// Source — откуда сервис берёт данные: Sync обновляет базу у брокера, Read собирает снимок из базы.
type Source interface {
	Sync(ctx context.Context) error
	Read(ctx context.Context) (*load.Data, error)
}

// PortfolioService — сервис портфеля для окна. Держит текущий снимок данных: методы окна читают
// его без блокировок, после синхронизации новый снимок подменяет старый целиком.
type PortfolioService struct {
	source Source
	base   string
	logger *slog.Logger
	data   atomic.Pointer[load.Data]
	notify func() // сообщает окну о новом снимке; в ServiceStartup — событие Wails
}

// NewPortfolioService — сервис портфеля поверх источника данных source.
func NewPortfolioService(source Source, base string, logger *slog.Logger) *PortfolioService {
	return &PortfolioService{source: source, base: base, logger: logger, notify: func() {}}
}

// ServiceStartup вызывается Wails при запуске приложения. Окно не ждёт данных:
// снимок собирается в фоне, ctx отменяется при закрытии приложения.
func (s *PortfolioService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.notify = func() { application.Get().Event.Emit(EventDataUpdated) }
	go s.start(ctx)
	return nil
}

// start — сначала снимок из того, что уже есть в базе, потом синхронизация и новый снимок.
func (s *PortfolioService) start(ctx context.Context) {
	if d, err := s.source.Read(ctx); err != nil {
		s.logger.Warn("read before sync failed", "error", err)
	} else {
		s.data.Store(d)
		s.notify()
	}
	s.refresh(ctx)
}

// refresh обновляет базу у брокера и собирает новый снимок. Если синхронизация не удалась,
// снимок собирается из того, что есть в базе; если не удалось собрать снимок — остаётся старый.
func (s *PortfolioService) refresh(ctx context.Context) {
	if err := s.source.Sync(ctx); err != nil {
		s.logger.Warn("sync failed, using stored data", "error", err)
	}
	d, err := s.source.Read(ctx)
	if err != nil {
		s.logger.Error("read failed, keeping previous data", "error", err)
		return
	}
	s.data.Store(d)
	s.notify()
}

// Ready — собран ли снимок. До первого снимка окно не вызывает методы данных и ждёт EventDataUpdated.
func (s *PortfolioService) Ready() bool { return s.data.Load() != nil }

// snapshot — текущий снимок или ErrNotReady, если его ещё нет.
func (s *PortfolioService) snapshot() (*load.Data, error) {
	d := s.data.Load()
	if d == nil {
		return nil, ErrNotReady
	}
	return d, nil
}
