package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// operationsOverlap — насколько раньше последней сохранённой операции начинается докачка:
// операции за последние дни брокер ещё может поменять (статус, сумма).
const operationsOverlap = 30 * 24 * time.Hour

// syncOperations докачивает операции каждого счёта: с последней сохранённой минус operationsOverlap,
// а если операций ещё нет — с открытия счёта. Операции без ID не сохраняются.
// full — скачать все операции с открытия счёта и заменить ими операции счёта в базе целиком,
// только после успешной загрузки счёта: обрыв на счёте оставляет его прежние операции.
func (l *Loader) syncOperations(ctx context.Context, full bool) error {
	accounts, err := l.readAccounts(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	var errs []error
	saved, skipped := 0, 0
	for _, acc := range filterAccounts(accounts) {
		from := acc.OpenedDate
		if last, ok, err := l.st.LastOperationDate(ctx, acc.ID); err != nil {
			return err
		} else if ok && !full {
			from = last.Add(-operationsOverlap)
		}

		ops, err := l.api().GetOperationsByCursor(ctx, tinvest.OperationsFilter{AccountID: acc.ID, From: &from, To: &now})
		if err != nil {
			errs = append(errs, fmt.Errorf("account %s: %w", acc.ID, err))
			continue
		}
		rows := make([]store.Operation, 0, len(ops))
		for _, op := range ops {
			if op.ID == "" {
				skipped++
				continue
			}
			raw, err := json.Marshal(op)
			if err != nil {
				return fmt.Errorf("marshal operation %s: %w", op.ID, err)
			}
			rows = append(rows, store.Operation{AccountID: acc.ID, ID: op.ID, Date: op.Date, Raw: raw})
		}
		save := l.st.SaveOperations
		if full {
			save = func(ctx context.Context, ops []store.Operation) error {
				return l.st.ReplaceOperations(ctx, acc.ID, ops)
			}
		}
		if err := save(ctx, rows); err != nil {
			return fmt.Errorf("save operations %s: %w", acc.ID, err)
		}
		saved += len(rows)
	}
	l.logger.Info("operations synced", "full", full, "saved", saved, "skipped_without_id", skipped, "failed_accounts", len(errs))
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
