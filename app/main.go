package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"

	"github.com/joho/godotenv"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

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
	os.Exit(start())
}

// start настраивает лог: stderr и файл logs/fireball.log рядом с базой. Файл не открылся — только stderr,
// запуск не останавливается. Стандартный log (туда пишет WebView2) идёт туда же через slog.
func start() int {
	logger := newLogger(os.Stderr, slog.LevelInfo)
	slog.SetDefault(logger)
	dbPath, err := prepare()
	if err != nil {
		logger.Error("fatal", "error", err)
		return 1
	}
	dir := logDir(dbPath)
	w, closeLog := withLogFile(os.Stderr, dir, logMaxSize)
	defer closeLog()
	logger = newLogger(w, slog.LevelInfo)
	slog.SetDefault(logger)
	// Wails на Info пишет строку на каждый файл фронтенда: ему только Warn и Error.
	if err := run(logger, newLogger(w, slog.LevelWarn), dbPath, dir); err != nil {
		logger.Error("fatal", "error", err)
		return 1
	}
	return 0
}

// prepare читает необязательный .env (FIREBALL_DB может быть там) и даёт путь к базе.
func prepare() (string, error) {
	if _, err := os.Stat("../.env"); err == nil {
		if err := godotenv.Load("../.env"); err != nil {
			return "", fmt.Errorf("load ../.env: %w", err)
		}
	}
	return store.Path()
}

func run(logger, wailsLogger *slog.Logger, dbPath, logDir string) error {
	// В пути имя пользователя: только на уровне Debug.
	logger.Debug("db path", "path", dbPath)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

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
		Logger:      wailsLogger,
		Services: []application.Service{
			application.NewService(ui.NewPortfolioService(loader, keychain.Save, baseCurrency, logger)),
			application.NewService(&LogService{dir: logDir}),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: logos(st, logger),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Fireball Outcome",
		// Высота — чтобы экран ввода токена (шапка, инструкция, поле, кнопка) помещался без прокрутки.
		Width:  1340,
		Height: 860,
		// Минимум: шапка со всеми сокращениями при 10 счетах в одну строку (по замеру 1218px, плюс более
		// длинная строка «Обновлено», рамка и полоса прокрутки Windows), по высоте видны шапка, сводка
		// и график (~714px, плюс заголовок Windows). На Windows это размер окна с рамкой, на macOS содержимого.
		MinWidth:  1340,
		MinHeight: 760,
		// При запуске окно развёрнуто на рабочую область (Windows maximise), не во весь экран;
		// 1340×860 — размер, когда его вернут из развёрнутого.
		StartState: application.WindowStateMaximised,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		// У приложения только тёмная тема: на Windows заголовок и рамка тёмные при любой теме системы.
		// CustomTheme (цвет как у фона окна) работает только на Windows 11, на 10 остаётся тёмная тема.
		Windows: application.WindowsWindow{
			Theme: application.Dark,
			CustomTheme: application.ThemeSettings{
				DarkModeActive:   windowFrame(),
				DarkModeInactive: windowFrame(),
			},
		},
		BackgroundColour: application.NewRGB(windowBg.r, windowBg.g, windowBg.b),
		URL:              "/",
	})

	// На macOS Wails v3.0.0 применяет StartState (zoom) сразу после создания окна, до показа: оно
	// показывается позже, после загрузки страницы, и остаётся 1340×860. Разворачиваем, когда окно
	// впервые стало активным; уже развёрнутое Maximise не трогает. Maximise снимает минимальный размер
	// (DisableSizeConstraints), а вернул бы его только UnMaximise из кода: выход из развёрнутого кнопкой
	// окна делает macOS, и минимума бы не было. Поэтому он возвращается сразу.
	var maximise sync.Once
	window.OnWindowEvent(events.Mac.WindowDidBecomeKey, func(*application.WindowEvent) {
		maximise.Do(func() {
			window.Maximise()
			window.EnableSizeConstraints()
		})
	})

	if err := app.Run(); err != nil {
		return fmt.Errorf("run app: %w", err)
	}
	return nil
}

type rgb struct{ r, g, b uint8 }

// windowBg: фон окна, он же цвет заголовка и рамки на Windows.
var windowBg = rgb{6, 7, 15}

// windowTitleText: как основной текст окна (--fg в style.css).
var windowTitleText = rgb{242, 243, 245}

// windowFrame даёт новый набор цветов: Wails хранит указатели, общий набор не делим.
func windowFrame() *application.WindowTheme {
	return &application.WindowTheme{
		TitleBarColour:  application.NewRGBPtr(windowBg.r, windowBg.g, windowBg.b),
		BorderColour:    application.NewRGBPtr(windowBg.r, windowBg.g, windowBg.b),
		TitleTextColour: application.NewRGBPtr(windowTitleText.r, windowTitleText.g, windowTitleText.b),
	}
}
