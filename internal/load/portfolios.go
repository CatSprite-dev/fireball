package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// syncPortfolios сохраняет текущий портфель каждого открытого счёта целиком; в базе — последний.
func (l *Loader) syncPortfolios(ctx context.Context) error {
	accounts, err := l.readAccounts(ctx)
	if err != nil {
		return err
	}
	// Счета — одновременно. Ошибка брокера по счёту не останавливает остальные (errs — по порядку счетов),
	// ошибка marshal — всё.
	var open []tinvest.Account
	for _, acc := range filterAccounts(accounts) {
		if acc.Status != string(tinvest.AccountStatusClosed) {
			open = append(open, acc)
		}
	}
	type result struct {
		row *store.Portfolio
		err error
	}
	results := make([]result, len(open))
	g, gctx := errgroup.WithContext(ctx)
	for i, acc := range open {
		g.Go(func() error {
			p, err := l.api().GetPortfolio(gctx, acc.ID, l.base)
			if err != nil {
				results[i].err = fmt.Errorf("account %s: %w", acc.ID, err)
				return nil
			}
			raw, err := json.Marshal(p)
			if err != nil {
				return fmt.Errorf("marshal portfolio %s: %w", acc.ID, err)
			}
			results[i].row = &store.Portfolio{AccountID: acc.ID, Raw: raw, FetchedAt: time.Now()}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	var rows []store.Portfolio
	var errs []error
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, r.err)
			continue
		}
		rows = append(rows, *r.row)
	}
	if err := l.st.SavePortfolios(ctx, rows); err != nil {
		return fmt.Errorf("save portfolios: %w", err)
	}
	l.logger.Info("portfolios synced", "saved", len(rows), "failed_accounts", len(errs))
	return errors.Join(errs...)
}

// readPortfolios читает последние портфели из базы: ID счёта → портфель.
func (l *Loader) readPortfolios(ctx context.Context) (map[string]*tinvest.Portfolio, error) {
	rows, err := l.st.Portfolios(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]*tinvest.Portfolio, len(rows))
	for _, row := range rows {
		var p tinvest.Portfolio
		if err := json.Unmarshal(row.Raw, &p); err != nil {
			return nil, fmt.Errorf("unmarshal portfolio %s: %w", row.AccountID, err)
		}
		result[row.AccountID] = &p
	}
	return result, nil
}
