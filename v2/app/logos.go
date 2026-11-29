package main

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/CatSprite-dev/fireball/v2/internal/store"
)

// logos отдаёт окну логотипы бумаг по адресу /logos/<имя файла> из базы; остальные запросы — дальше.
// Логотип в базе не меняется (обновление не делаем), поэтому окну можно его кешировать.
func logos(st *store.Store, logger *slog.Logger) application.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name, ok := strings.CutPrefix(r.URL.Path, "/logos/")
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			image, found, err := st.LogoImage(r.Context(), name)
			if err != nil {
				logger.Warn("logo not read", "error", err)
				http.Error(w, "logo not read", http.StatusInternalServerError)
				return
			}
			if !found {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "max-age=86400")
			w.Write(image)
		})
	}
}
