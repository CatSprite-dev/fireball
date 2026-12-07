package load

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/tinvest"
)

// syncLogos докачивает логотипы позиций из каталога и инструментов из целей, которых ещё нет в базе.
// Скачанные не обновляются; которых у брокера нет — запрашиваются снова не раньше чем через notFoundRetry.
func (l *Loader) syncLogos(ctx context.Context) error {
	b, err := l.readBook(ctx)
	if err != nil {
		return err
	}
	var names []string
	for _, entry := range b.catalog(l.base) {
		if entry.Logo != "" && !slices.Contains(names, entry.Logo) {
			names = append(names, entry.Logo)
		}
	}
	for _, name := range b.targetLogos() {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return l.downloadLogos(ctx, names, time.Now())
}

// downloadLogos скачивает из names те логотипы, которых нет в базе, и записывает результат,
// в том числе «у брокера нет».
func (l *Loader) downloadLogos(ctx context.Context, names []string, now time.Time) error {
	states, err := l.st.LogoStates(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(states))
	for _, s := range states {
		known[s.Name] = !s.NotFound || now.Sub(s.FetchedAt) < notFoundRetry
	}

	// Логотипы — одновременно; ошибка одного не останавливает остальные, в результате — первая по порядку names.
	var missing []string
	for _, name := range names {
		if !known[name] {
			missing = append(missing, name)
		}
	}
	type result struct {
		row *store.Logo
		err error
	}
	results := make([]result, len(missing))
	var g errgroup.Group
	for i, name := range missing {
		g.Go(func() error {
			image, err := l.api().GetLogo(ctx, name)
			if errors.Is(err, tinvest.ErrLogoNotFound) {
				results[i].row = &store.Logo{Name: name, FetchedAt: now, NotFound: true}
				return nil
			}
			if err != nil {
				results[i].err = fmt.Errorf("logo %s: %w", name, err)
				return nil
			}
			results[i].row = &store.Logo{Name: name, Image: image, FetchedAt: now}
			return nil
		})
	}
	g.Wait()
	var rows []store.Logo
	var firstErr error
	requested, notFound, failed := len(missing), 0, 0
	for _, r := range results {
		if r.err != nil {
			if firstErr == nil {
				firstErr = r.err
			}
			failed++
			continue
		}
		if r.row.NotFound {
			notFound++
		}
		rows = append(rows, *r.row)
	}
	if err := l.st.SaveLogos(ctx, rows); err != nil {
		return fmt.Errorf("save logos: %w", err)
	}
	l.logger.Info("logos synced", "requested", requested, "not_found", notFound, "failed", failed)
	return firstErr
}

// readLogos — имена логотипов, которые уже скачаны.
func (l *Loader) readLogos(ctx context.Context) (map[string]bool, error) {
	states, err := l.st.LogoStates(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]bool, len(states))
	for _, s := range states {
		if !s.NotFound {
			result[s.Name] = true
		}
	}
	return result, nil
}
