package main

import (
	"log/slog"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/CatSprite-dev/fireball/v2/internal/update"
)

const eventUpdateProgress = "fireball:update:progress"

func configureUpdates(service *update.UpdateService, app *application.App, logger *slog.Logger) {
	executable, _ := os.Executable()
	if !update.SupportsAppUpdate(appVersion, runtime.GOOS, runtime.GOARCH, executable) {
		return
	}
	cfg, err := update.Config(appVersion, nil)
	if err == nil {
		err = app.Updater.Init(cfg)
	}
	if err != nil {
		update.Configure(service, nil, nil, err)
		logger.Warn("updater unavailable")
		return
	}
	var emit func(update.Progress)
	if app.Event != nil {
		emit = func(p update.Progress) { app.Event.Emit(eventUpdateProgress, p) }
		app.Event.On(updater.EventDownloadProgress, func(e *application.CustomEvent) {
			if p, ok := e.Data.(updater.Progress); ok {
				percent := float64(-1)
				if p.Total > 0 {
					percent = min(100, max(0, 100*float64(p.Written)/float64(p.Total)))
				}
				emit(update.Progress{Stage: "download", Percent: percent})
			}
		})
		app.Event.On(updater.EventVerifying, func(*application.CustomEvent) {
			emit(update.Progress{Stage: "verify", Percent: -1})
		})
	}
	update.Configure(service, app.Updater, emit, nil)
}
