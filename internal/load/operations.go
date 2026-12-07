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

// operationsOverlap — насколько раньше последней сохранённой операции начинается докачка:
// операции за последние дни брокер ещё может поменять (статус, сумма).
const operationsOverlap = 30 * 24 * time.Hour

// syncOperations докачивает операции каждого счёта: с последней сохранённой минус operationsOverlap,
// а если операций ещё нет — с открытия счёта. Операции без ID не сохраняются.
func (l *Loader) syncOperations(ctx context.Context) error {
	accounts, err := l.readAccounts(ctx)
	if err != nil {
		return err
	}
	// Счета — одновременно, страницы курсора одного счёта — по порядку (внутри GetOperationsByCursor).
	// Ошибка брокера по счёту не останавливает остальные (errs — по порядку счетов), ошибка базы
	// или marshal — всё.
	now := time.Now()
	list := filterAccounts(accounts)
	type result struct {
		saved, skipped int
		err            error
	}
	results := make([]result, len(list))
	g, gctx := errgroup.WithContext(ctx)
	for i, acc := range list {
		g.Go(func() error {
			from := acc.OpenedDate
			if last, ok, err := l.st.LastOperationDate(gctx, acc.ID); err != nil {
				return err
			} else if ok {
				from = last.Add(-operationsOverlap)
			}

			ops, err := l.api().GetOperationsByCursor(gctx, tinvest.OperationsFilter{AccountID: acc.ID, From: &from, To: &now})
			if err != nil {
				results[i].err = fmt.Errorf("account %s: %w", acc.ID, err)
				return nil
			}
			rows := make([]store.Operation, 0, len(ops))
			for _, op := range ops {
				if op.ID == "" {
					results[i].skipped++
					continue
				}
				raw, err := json.Marshal(op)
				if err != nil {
					return fmt.Errorf("marshal operation %s: %w", op.ID, err)
				}
				rows = append(rows, store.Operation{AccountID: acc.ID, ID: op.ID, Date: op.Date, Raw: raw})
			}
			if err := l.st.SaveOperations(gctx, rows); err != nil {
				return fmt.Errorf("save operations %s: %w", acc.ID, err)
			}
			results[i].saved = len(rows)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	var errs []error
	saved, skipped := 0, 0
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, r.err)
		}
		saved += r.saved
		skipped += r.skipped
	}
	l.logger.Info("operations synced", "saved", saved, "skipped_without_id", skipped, "failed_accounts", len(errs))
	return errors.Join(errs...)
}

// readAllOperations — операции всех поддерживаемых счетов из базы.
func (l *Loader) readAllOperations(ctx context.Context) ([]tinvest.Operation, error) {
	accounts, err := l.readAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var all []tinvest.Operation
	for _, acc := range filterAccounts(accounts) {
		ops, err := l.readOperations(ctx, acc.ID)
		if err != nil {
			return nil, err
		}
		all = append(all, ops...)
	}
	return all, nil
}

// readOperations читает операции счёта из базы.
func (l *Loader) readOperations(ctx context.Context, accountID string) ([]tinvest.Operation, error) {
	rows, err := l.st.Operations(ctx, accountID)
	if err != nil {
		return nil, err
	}
	ops := make([]tinvest.Operation, 0, len(rows))
	for _, row := range rows {
		var op tinvest.Operation
		if err := json.Unmarshal(row.Raw, &op); err != nil {
			return nil, fmt.Errorf("unmarshal operation %s: %w", row.ID, err)
		}
		ops = append(ops, op)
	}
	return ops, nil
}
