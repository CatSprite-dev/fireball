package update

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

var (
	errUpdateBusy         = errors.New("UPDATE_BUSY")
	errUpdateUnsupported  = errors.New("UPDATE_UNSUPPORTED")
	errUpdateCheck        = errors.New("UPDATE_CHECK_FAILED")
	errUpdateInstall      = errors.New("UPDATE_INSTALL_FAILED")
	errUpdateRestart      = errors.New("UPDATE_RESTART_FAILED")
	errUpdateConfirmAgain = errors.New("UPDATE_CONFIRM_AGAIN")
)

type updateEngine interface {
	Check(context.Context) (*updater.Release, error)
	DownloadAndInstall(context.Context) error
	Restart(context.Context) error
}

type UpdateOffer struct {
	Version string `json:"version"`
}

type Progress struct {
	Stage   string  `json:"stage"`
	Percent float64 `json:"percent"`
}

// UpdateService принимает согласие через Install. Проверка не готовит и не устанавливает файлы.
type UpdateService struct {
	gate             sync.Mutex
	engine           updateEngine
	unavailable      bool
	pendingVersion   string
	restartRequested atomic.Bool
	beginExclusive   func() (func(), bool)
	emit             func(Progress)
}

func NewService(beginExclusive func() (func(), bool)) *UpdateService {
	return &UpdateService{beginExclusive: beginExclusive}
}

// Configure connects the update engine before the application starts serving requests.
func Configure(s *UpdateService, engine updateEngine, emit func(Progress), err error) {
	if err != nil {
		s.unavailable = true
		return
	}
	s.engine = engine
	s.emit = emit
}

// RestartRequested reports whether shutdown is part of an update.
func RestartRequested(s *UpdateService) bool { return s.restartRequested.Load() }

func SupportsAppUpdate(version, platform, arch, executable string) bool {
	// Локальная сборка не должна подменять свой бинарник релизным. На macOS
	// артефакт содержит весь bundle; отдельно запущенный бинарник им не заменяем.
	if version == "" || version == "0.0.0-dev" || executable == "" {
		return false
	}
	switch platform {
	case "windows":
		return arch == "amd64"
	case "darwin":
		macOS := filepath.Dir(executable)
		contents := filepath.Dir(macOS)
		bundle := filepath.Dir(contents)
		return (arch == "amd64" || arch == "arm64") && filepath.Base(macOS) == "MacOS" &&
			filepath.Base(contents) == "Contents" && filepath.Ext(bundle) == ".app"
	default:
		return false
	}
}

func (s *UpdateService) progress(stage string, percent float64) {
	if s.emit != nil {
		s.emit(Progress{Stage: stage, Percent: percent})
	}
}

// Check запоминает только последнюю версию, которую окно может предложить установить.
func (s *UpdateService) Check(ctx context.Context) (*UpdateOffer, error) {
	if !s.gate.TryLock() {
		return nil, errUpdateBusy
	}
	defer s.gate.Unlock()
	s.pendingVersion = ""
	if s.restartRequested.Load() {
		return nil, errUpdateBusy
	}
	if s.unavailable {
		return nil, errUpdateCheck
	}
	if s.engine == nil {
		return nil, errUpdateUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	rel, err := s.engine.Check(ctx)
	if err != nil {
		return nil, errUpdateCheck
	}
	if rel == nil {
		return nil, nil
	}
	s.pendingVersion = rel.Version
	return &UpdateOffer{Version: rel.Version}, nil
}

// Install скачивает только явно выбранную версию. Wails сначала проверяет подпись и готовит
// файлы, затем перезапускает приложение штатно. Блокировку передаём завершению процесса.
func (s *UpdateService) Install(ctx context.Context, version string) error {
	if !s.gate.TryLock() {
		return errUpdateBusy
	}
	defer s.gate.Unlock()
	if s.restartRequested.Load() {
		return errUpdateBusy
	}
	if s.engine == nil || version == "" || version != s.pendingVersion {
		return errUpdateConfirmAgain
	}
	release, ok := s.beginExclusive()
	if !ok {
		return errUpdateBusy
	}
	defer func() {
		if !s.restartRequested.Load() {
			release()
		}
	}()

	s.progress("download", -1)
	downloadCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := s.engine.DownloadAndInstall(downloadCtx); err != nil || downloadCtx.Err() != nil {
		return errUpdateInstall
	}
	s.progress("restart", -1)
	// Wails может вызвать OnShutdown внутри Restart, до его возврата.
	s.restartRequested.Store(true)
	if err := s.engine.Restart(ctx); err != nil {
		s.restartRequested.Store(false)
		return errUpdateRestart
	}

	// Helper ждёт выхода процесса. Не пускаем новые операции с пользовательскими данными до завершения.
	s.pendingVersion = ""
	return nil
}
