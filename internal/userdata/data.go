package userdata

import (
	"errors"
	"os"

	"github.com/CatSprite-dev/fireball/v2/internal/keychain"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/ui"
)

func ReplaceToken(token string) (func() error, error) {
	if os.Getenv("T_INVEST_TOKEN_ALL") != "" {
		return nil, errors.New("Токен задан через T_INVEST_TOKEN_ALL. Уберите переменную и перезапустите приложение.")
	}
	restore, err := keychain.Replace(token)
	if err != nil {
		return nil, errors.New("Не удалось сохранить токен. Проверьте доступ к системному хранилищу.")
	}
	return restore, nil
}

type DataService struct {
	portfolio *ui.PortfolioService
	dbPath    string
	store     *store.Store
	closeLog  func()
}

func NewDataService(portfolio *ui.PortfolioService, dbPath string, st *store.Store, closeLog func()) *DataService {
	return &DataService{portfolio: portfolio, dbPath: dbPath, store: st, closeLog: closeLog}
}

// RemoveData возвращает ошибку, пока можно продолжать работу. После закрытия базы
// окно должно завершить приложение и показать предупреждение при неполной очистке.
func (s *DataService) RemoveData() (string, error) {
	if os.Getenv("T_INVEST_TOKEN_ALL") != "" {
		return "", errors.New("Для удаления данных уберите T_INVEST_TOKEN_ALL и перезапустите приложение.")
	}
	if err := validateCleanup(s.dbPath); err != nil {
		return "", errors.New("Не удалось подтвердить безопасный путь к данным. Удаление доступно только для стандартной папки Fireball без перенаправлений.")
	}
	release, ok := ui.BeginExclusiveUserDataOperation(s.portfolio)
	if !ok {
		return "", errors.New("Дождитесь окончания обновления и повторите удаление.")
	}
	if err := keychain.Delete(); err != nil {
		release()
		return "", errors.New("Не удалось удалить токен из системного хранилища. Файлы сохранены.")
	}
	// Не освобождаем блокировку до выхода, чтобы фоновое обновление не создало файлы заново.
	err := s.store.Close()
	s.closeLog()
	if err != nil {
		return "Токен удалён. Не удалось закрыть базу данных. Файлы сохранены.", nil
	}
	if err := cleanupFiles(s.dbPath); err != nil {
		return "Токен удалён. Не все файлы удалось удалить. Проверьте папку данных Fireball.", nil
	}
	return "", nil
}
