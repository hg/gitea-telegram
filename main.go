package main

// Gitea/Forgejo -> Telegram notification bot.
//
// Startup order: auth server -> holidays preload -> bot launch
// (async, fatal on error) -> setMyCommands -> notification loop.
// Shutdown closes the auth HTTP server via http.Server.Shutdown.

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hg/gitea-telegram/internal/gitea"
	"github.com/hg/gitea-telegram/internal/telegram"
)

type App struct {
	cfg      *Config
	store    *Store
	bot      *telegram.Bot
	gitea    *gitea.Client
	holidays *HolidayStore
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store, err := NewStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Ping(ctx); err != nil {
		return fmt.Errorf("could not connect to database: %w", err)
	}

	app := &App{
		cfg:      cfg,
		store:    store,
		bot:      telegram.NewBot(cfg.TelegramToken, nil, ""),
		gitea:    gitea.NewClient(cfg.GiteaURL, cfg.GiteaToken),
		holidays: NewHolidayStore(),
	}
	app.registerHandlers()

	authServer := app.newAuthServer()
	authErr := make(chan error, 1)
	go func() {
		if err := authServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("auth server failed", "error", err)
			authErr <- err
			stop()
		}
	}()

	// Holidays preload (first attempt inline).
	holidayClient := &http.Client{Timeout: 30 * time.Second}
	firstDelay := 2 * 7 * 24 * time.Hour
	if cfg.GoogleAPIKey != "" {
		loadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := app.holidays.UpdateOnce(loadCtx, cfg.GoogleAPIKey, holidayClient); err != nil {
			slog.Error("could not update holidays", "error", err)
			firstDelay = 3 * time.Hour
		}
		cancel()
	}
	go app.holidays.RunLoop(ctx, cfg.GoogleAPIKey, holidayClient, firstDelay)

	// bot.Launch resolves only after long polling stops, so accepting
	// it here would prevent the notification loop below from ever
	// starting. Fire and forget, but fail loudly on launch errors
	// (e.g. an invalid token or a polling conflict).
	launchErr := make(chan error, 1)
	go func() {
		if err := app.bot.Launch(ctx); err != nil {
			slog.Error("could not launch telegram bot", "error", err)
			launchErr <- err
			stop()
			return
		}
		launchErr <- nil
	}()

	if err := app.bot.SetMyCommands(ctx, []telegram.BotCommand{
		{Command: "/help", Description: "получить справку"},
		{Command: "/subscribe", Description: "подписаться на уведомления"},
		{Command: "/unsubscribe", Description: "отписаться от уведомлений"},
		{Command: "/settings", Description: "изменение настроек подписки"},
	}); err != nil {
		slog.Error("could not set bot commands", "error", err)
	}

	go app.notifyLoop(ctx)

	slog.Info("application started")

	var fatalErr error
	select {
	case err := <-launchErr:
		fatalErr = err
	case err := <-authErr:
		fatalErr = err
		stop()
		// Wait for the poll goroutine (offset sync, in-flight handlers).
		<-launchErr
	case <-ctx.Done():
		// Signal, or a fatal path that called stop(): wait for the
		// poll goroutine to finish (offset-sync defer, in-flight
		// handlers) before shutting down, and surface any fatal
		// launch/auth error that raced with the signal.
		if err := <-launchErr; err != nil {
			fatalErr = err
		}
		select {
		case err := <-authErr:
			if fatalErr == nil {
				fatalErr = err
			}
		default:
		}
	}

	slog.Info("stopping auth server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := authServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("could not shut down auth server", "error", err)
	}
	slog.Info("stopping pg pool")
	return fatalErr
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(-1)
	}
}
