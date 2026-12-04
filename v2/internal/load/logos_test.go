package load

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
)

func TestDownloadLogos(t *testing.T) {
	// CDN: «b» есть, «missing» — 403, как отвечает брокер на несуществующий логотип.
	transport := &fakeTransport{respond: func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "missing") {
			return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("<Error/>")), Header: http.Header{}}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("png:" + r.URL.Path)), Header: http.Header{}}, nil
	}}
	saved := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = saved })

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fireball.db"), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, time.March, 1, 10, 0, 0, 0, time.UTC)
	// «a» уже скачан.
	if err := st.SaveLogos(ctx, []store.Logo{{Name: "a.png", Image: []byte("png-a"), FetchedAt: now}}); err != nil {
		t.Fatal(err)
	}

	l := New(st, "RUB", logger)
	l.UseToken("token")
	names := []string{"a.png", "b.png", "missing.png"}
	if err := l.downloadLogos(ctx, names, now); err != nil {
		t.Fatal(err)
	}
	// запрошены только недостающие, по адресу <имя>x160.png, без токена.
	// Логотипы качаются одновременно, порядок запросов не важен.
	slices.Sort(transport.methods)
	if want := []string{"bx160.png", "missingx160.png"}; strings.Join(transport.methods, " ") != strings.Join(want, " ") {
		t.Errorf("запросы %v, want %v", transport.methods, want)
	}
	if img, ok, _ := st.LogoImage(ctx, "b.png"); !ok || string(img) != "png:/bx160.png" {
		t.Errorf("b.png: %q %v", img, ok)
	}
	if _, ok, _ := st.LogoImage(ctx, "missing.png"); ok {
		t.Error("missing.png не должен быть картинкой")
	}

	// второй раз: всё известно, «нет» не запрашивается повторно.
	transport.methods = nil
	if err := l.downloadLogos(ctx, names, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(transport.methods) != 0 {
		t.Errorf("повторные запросы: %v", transport.methods)
	}
}
