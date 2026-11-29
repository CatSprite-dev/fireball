package load

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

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

	var rows []store.Logo
	var firstErr error
	requested, notFound, failed := 0, 0, 0
	for _, name := range names {
		if known[name] {
			continue
		}
		requested++
		image, err := l.api().GetLogo(ctx, name)
		if errors.Is(err, tinvest.ErrLogoNotFound) {
			rows = append(rows, store.Logo{Name: name, FetchedAt: now, NotFound: true})
			notFound++
			continue
		}
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("logo %s: %w", name, err)
			}
			failed++
			continue
		}
		rows = append(rows, store.Logo{Name: name, Image: image, FetchedAt: now})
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
