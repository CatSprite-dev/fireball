package load

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/series"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// IndexTickers — индексы, которые собираются в снимок и с которыми окно умеет сравнивать.
var IndexTickers = []string{"MCFTR"}

// Data — неизменяемый снимок всех данных для расчётов. После Read не меняется:
// новый снимок собирается заново и подменяет старый целиком.
type Data struct {
	Portfolio *Portfolio
	Market    *Market
	Indexes   map[string]series.Series // тикер индекса → значения по торговым дням; индекса может не быть
	Today     time.Time                // день, на который собран снимок
}

// Sync обновляет базу у брокера и ничего не возвращает, кроме ошибки.
// Ошибка брокера в одной таблице не останавливает остальные; общая ошибка — только если не удалось ничего.
// Если первый шаг (счета) не дошёл до брокера по сети, остальные шаги не запускаются:
// без сети каждый из них упёрся бы в те же повторы клиента.
func (l *Loader) Sync(ctx context.Context) error {
	start := time.Now()
	steps := []struct {
		table string
		sync  func(context.Context) error
	}{
		{"accounts", l.syncAccounts},
		{"operations", l.syncOperations},
		{"portfolios", l.syncPortfolios},
		{"instruments", l.syncInstruments},
		{"candles", l.syncCandles},
		{"accrued", l.syncAccrued},
	}

	var errs []error
	for i, step := range steps {
		err := step.sync(ctx)
		if i == 0 && isNetworkError(err) {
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

// Read собирает снимок только из базы, без запросов к брокеру.
// Рынок и индексы — с первой операции минус 30 дней по сегодня.
func (l *Loader) Read(ctx context.Context) (*Data, error) {
	start := time.Now()
	today := series.Day(time.Now())

	p, err := l.readPortfolio(ctx)
	if err != nil {
		return nil, err
	}
	from := today
	if len(p.Events) > 0 {
		from = series.Day(p.Events[0].Date)
	}
	from = from.AddDate(0, 0, -30)

	m, err := l.readMarket(ctx, p, from, time.Now())
	if err != nil {
		return nil, err
	}
	// Индекса может не быть у брокера: без него снимок собирается, сравнение с ним вернёт ошибку.
	indexes := make(map[string]series.Series, len(IndexTickers))
	for _, ticker := range IndexTickers {
		index, err := l.readIndex(ctx, ticker, from, time.Now())
		if err != nil {
			l.logger.Warn("index not loaded", "index", ticker, "error", err)
			continue
		}
		indexes[ticker] = index
	}

	l.logger.Info("data read", "duration", time.Since(start))
	return &Data{Portfolio: p, Market: m, Indexes: indexes, Today: today}, nil
}

// isNetworkError — запрос не дошёл до брокера: нет соединения, DNS, таймаут. Ответ брокера
// с HTTP-статусом (tinvest.APIError) — не сетевая ошибка.
func isNetworkError(err error) bool {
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
