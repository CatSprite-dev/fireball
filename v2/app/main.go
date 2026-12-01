package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/joho/godotenv"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/CatSprite-dev/fireball/v2/internal/keychain"
	"github.com/CatSprite-dev/fireball/v2/internal/load"
	"github.com/CatSprite-dev/fireball/v2/internal/store"
	"github.com/CatSprite-dev/fireball/v2/internal/ui"
)

const baseCurrency = "RUB"

// Фронтенд из frontend/dist встраивается в бинарник.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	if _, err := os.Stat("../.env"); err == nil {
		if err := godotenv.Load("../.env"); err != nil {
			return fmt.Errorf("load ../.env: %w", err)
		}
	}
	dbPath := os.Getenv("FIREBALL_DB")
	if dbPath == "" {
		return errors.New("FIREBALL_DB is not set: put it in v2/.env or the environment")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return fmt.Errorf("create db dir: %w", err)
	}
	// Временная база от перекачки, прерванной закрытием программы, больше не нужна.
	if err := store.RemoveTemp(dbPath, logger); err != nil {
		logger.Warn("temp db not removed", "error", err)
	}
	st, err := store.Open(ctx, dbPath, logger)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	// Токен для разработки берётся из .env и в хранилище не пишется; иначе — из системного хранилища.
	// Нет токена — окно покажет ввод токена, данные из базы читаются и без него.
	loader := load.New(st, baseCurrency, logger)
	token := os.Getenv("T_INVEST_TOKEN_ALL")
	if token == "" {
		saved, err := keychain.Load()
		if err != nil && !errors.Is(err, keychain.ErrNotFound) {
			logger.Warn("token not loaded from keychain", "error", err)
		}
		token = saved
	}
	if token != "" {
		loader.UseToken(token)
	}

	app := application.New(application.Options{
		Name:        "Fireball Outcome",
		Description: "Честный учёт инвестиций для клиентов Т-Инвестиций",
		Services: []application.Service{
			application.NewService(ui.NewPortfolioService(loader, keychain.Save, baseCurrency, logger)),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: logos(st, logger),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Fireball Outcome",
		Width:  1000,
		Height: 618,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		return fmt.Errorf("run app: %w", err)
	}
	return nil
}
