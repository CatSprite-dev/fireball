package ui

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// ErrNotReady — данных ещё нет. Окно до первых данных методы данных не вызывает (см. Ready),
// ошибка — страховка на случай, если вызов всё же пришёл раньше времени.
var ErrNotReady = errors.New("data not ready")

// EventDataUpdated — событие для окна: собраны новые данные, их надо запросить заново.
const EventDataUpdated = "data:updated"

// Source — откуда сервис берёт данные: Sync обновляет базу у брокера, Read собирает данные из базы.
type Source interface {
	Sync(ctx context.Context) error
	Read(ctx context.Context) (*load.Data, error)
}

// PortfolioService — сервис портфеля для окна. Держит текущие данные: методы окна читают
// их без блокировок, после синхронизации новые данные подменяют старые целиком.
type PortfolioService struct {
	source Source
	base   string
	logger *slog.Logger
	data   atomic.Pointer[load.Data]
	notify func() // сообщает окну о новых данных; в ServiceStartup — событие Wails
}

// NewPortfolioService — сервис портфеля поверх источника данных source.
func NewPortfolioService(source Source, base string, logger *slog.Logger) *PortfolioService {
	return &PortfolioService{source: source, base: base, logger: logger, notify: func() {}}
}

// ServiceStartup вызывается Wails при запуске приложения. Окно не ждёт данных:
// данные собираются в фоне, ctx отменяется при закрытии приложения.
func (s *PortfolioService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.notify = func() { application.Get().Event.Emit(EventDataUpdated) }
	go s.start(ctx)
	return nil
}

// start — сначала данные из того, что уже есть в базе, потом синхронизация и новые данные.
func (s *PortfolioService) start(ctx context.Context) {
	if d, err := s.source.Read(ctx); err != nil {
		s.logger.Warn("read before sync failed", "error", err)
	} else {
		s.data.Store(d)
		s.notify()
	}
	s.refresh(ctx)
}

// refresh обновляет базу у брокера и собирает новые данные. Если синхронизация не удалась,
// данные собираются из того, что есть в базе; если собрать не удалось — остаются старые.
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

// Ready — собраны ли данные. До первых данных окно не вызывает методы данных и ждёт EventDataUpdated.
func (s *PortfolioService) Ready() bool { return s.data.Load() != nil }

// current — текущие данные или ErrNotReady, если их ещё нет.
func (s *PortfolioService) current() (*load.Data, error) {
	d := s.data.Load()
	if d == nil {
		return nil, ErrNotReady
	}
	return d, nil
}
