package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/CatSprite-dev/fireball/v2/internal/load"
)

// ErrNotReady — данных ещё нет. Окно до первых данных методы данных не вызывает (см. Ready),
// ошибка — страховка на случай, если вызов всё же пришёл раньше времени.
var ErrNotReady = errors.New("data not ready")

// EventDataUpdated — событие для окна: собраны новые данные, их надо запросить заново.
const EventDataUpdated = "data:updated"

// EventDataFailed — событие для окна: собрать данные из базы не удалось, у окна прежние данные. Окно,
// которое ждало новых данных (Пропорции после SetTargets), перестаёт ждать: data:updated не придёт.
const EventDataFailed = "data:failed"

// EventSyncStatus — событие для окна: состояние синхронизации изменилось, его надо запросить (SyncStatus).
const EventSyncStatus = "sync:status"

// Source — откуда сервис берёт данные: Sync обновляет базу у брокера (в отчёте — ошибки шагов, которые
// не прошли; удачной синхронизацию делает err == nil), Read собирает данные из базы,
// Resync скачивает всё заново во временную базу и подменяет ею рабочую, только если прошли все шаги.
// Connect проверяет токен и подключает брокера; Connected — подключён ли он.
// SaveTargets заменяет цели Пропорций счёта и говорит, нужен ли обычный Sync, чтобы цены добавленных
// бумаг обновлялись вместе с остальными; SyncTargets докачивает только то, чего не хватает целям счёта
// (после Resync); TargetAccounts — счета, у которых в базе есть цели.
type Source interface {
	Sync(ctx context.Context, step func(name string)) (load.SyncReport, error)
	Resync(ctx context.Context, step func(name string)) error
	Read(ctx context.Context) (*load.Data, error)
	Connect(ctx context.Context, token string) error
	Connected() bool
	SaveTargets(ctx context.Context, accountID string, targets []load.Target) (needSync bool, err error)
	SyncTargets(ctx context.Context, accountID string) error
	TargetAccounts(ctx context.Context) ([]string, error)
}

// PortfolioService — сервис портфеля для окна. Держит текущие данные: методы окна читают
// их без блокировок, после синхронизации новые данные подменяют старые целиком.
type PortfolioService struct {
	source    Source
	saveToken func(token string) error // сохраняет проверенный токен; передаётся из main
	base      string
	logger    *slog.Logger
	data      atomic.Pointer[load.Data]
	notify    func() // сообщает окну о новых данных; в ServiceStartup — событие Wails
	// readFailed сообщает окну, что собрать данные не удалось (EventDataFailed); в ServiceStartup — событие Wails.
	readFailed func()
	// statusChanged сообщает окну, что состояние синхронизации изменилось; в ServiceStartup — событие Wails.
	statusChanged func()

	// lifetime — ctx из ServiceStartup: живёт, пока открыто приложение. На нём идёт фоновая
	// загрузка после SetToken: ctx вызова из окна отменяется, как только метод вернул ответ.
	lifetime atomic.Pointer[context.Context]

	// Обновление (Sync → Read) — одно за раз: syncing — идёт ли оно; новое, пока идёт, не запускается.
	// again — после текущего обновления сразу запустить ещё одно (новый токен из SetToken).
	syncing  atomic.Bool
	again    atomic.Bool
	statusMu sync.Mutex
	status   syncResult // итог последней синхронизации в этом запуске
	step     string     // шаг идущего обновления (load.Step*); пусто — обновление не идёт
	// unsupported — операции, которые не посчитать, из последнего показанного Read; пусто — таких нет.
	unsupported []UnsupportedType

	// Снимки собирают и refresh, и сохранение целей без синхронизации, одновременно. Read, начатый позже, видит в базе
	// всё, что видел начатый раньше: поэтому снимок подменяется, только если его Read начат позже
	// уже показанного (номер reads), иначе медленный старый Read затёр бы новые цели.
	reads      atomic.Int64
	publishing sync.Mutex
	published  int64
}

// NewPortfolioService — сервис портфеля поверх источника данных source;
// saveToken сохраняет токен, проверенный в SetToken.
func NewPortfolioService(source Source, saveToken func(string) error, base string, logger *slog.Logger) *PortfolioService {
	return &PortfolioService{source: source, saveToken: saveToken, base: base, logger: logger, notify: func() {}, readFailed: func() {}, statusChanged: func() {}}
}

// ServiceStartup вызывается Wails при запуске приложения. Окно не ждёт данных:
// данные собираются в фоне, ctx отменяется при закрытии приложения.
func (s *PortfolioService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.lifetime.Store(&ctx)
	s.notify = func() { application.Get().Event.Emit(EventDataUpdated) }
	s.readFailed = func() { application.Get().Event.Emit(EventDataFailed) }
	s.statusChanged = func() { application.Get().Event.Emit(EventSyncStatus) }
	go s.start(ctx)
	return nil
}

// start — сначала данные из того, что уже есть в базе, потом, если брокер подключён,
// синхронизация и новые данные. Без токена окно покажет ввод токена, Sync не запускается.
func (s *PortfolioService) start(ctx context.Context) {
	if err := s.publish(ctx); err != nil {
		s.logger.Warn("read before sync failed", "error", err)
	}
	if s.source.Connected() {
		s.refresh(ctx)
	}
}

// Connected — подключён ли брокер. Нет — окно показывает ввод токена.
func (s *PortfolioService) Connected() bool { return s.source.Connected() }

// SetToken проверяет токен у брокера, сохраняет его и запускает загрузку в фоне.
// Ошибка — понятным текстом для окна; токен в ней не встречается.
func (s *PortfolioService) SetToken(ctx context.Context, token string) error {
	if err := s.source.Connect(ctx, token); err != nil {
		s.logger.Warn("connect failed", "error", err)
		return connectError(err)
	}
	if err := s.saveToken(token); err != nil {
		s.logger.Warn("token not saved, it will be asked again on next start", "error", err)
	}

	// Если обновление уже идёт (со старым токеном), это не запустится, а после него — ещё одно, с новым.
	s.again.Store(true)
	go s.refresh(s.background())
	return nil
}

// background — ctx для работы в фоне после ответа окну: lifetime, а до ServiceStartup (в тестах) — Background.
func (s *PortfolioService) background() context.Context {
	if life := s.lifetime.Load(); life != nil {
		return *life
	}
	return context.Background()
}

// connectError — ошибка подключения текстом для окна.
func connectError(err error) error {
	if load.IsUnauthorized(err) {
		return errors.New("Токен не подошёл")
	}
	if load.IsCertificateError(err) {
		return errors.New("Не удалось проверить сертификат сервера Т-Инвестиций")
	}
	if load.IsNetworkError(err) {
		return errors.New("Не удаётся соединиться с сервером Т-Инвестиций. Если включён VPN, попробуйте его выключить или добавить tbank.ru в исключения")
	}
	return fmt.Errorf("Не удалось подключиться к брокеру: %w", err)
}

// publish собирает данные из базы и показывает их окну, если за это время не показали снимок,
// собранный позже. Ошибка Read — данные остаются прежними, окно получает EventDataFailed. Кроме load.UnsupportedError: в базе есть
// операции, которые не посчитать, и цифры (даже прежние) были бы неверны. Тогда данных у окна нет,
// а в SyncStatus список этих операций; следующий удачный Read его снимает.
func (s *PortfolioService) publish(ctx context.Context) error {
	seq := s.reads.Add(1)
	d, err := s.source.Read(ctx)
	var unsupported *load.UnsupportedError
	if err != nil && !errors.As(err, &unsupported) {
		s.readFailed()
		return err
	}
	s.publishing.Lock()
	defer s.publishing.Unlock()
	if seq < s.published {
		return err
	}
	s.published = seq
	if unsupported != nil {
		s.data.Store(nil)
		s.setUnsupported(groupUnsupported(unsupported))
		return err
	}
	s.data.Store(d)
	s.setUnsupported(nil)
	s.notify()
	return nil
}

// setUnsupported запоминает операции, которые не посчитать; окно узнаёт о смене через EventSyncStatus.
func (s *PortfolioService) setUnsupported(list []UnsupportedType) {
	s.statusMu.Lock()
	changed := len(s.unsupported) > 0 || len(list) > 0
	s.unsupported = list
	s.statusMu.Unlock()
	if changed {
		s.statusChanged()
	}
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
