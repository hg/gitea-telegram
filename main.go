package main

//go:generate env UPDATE_CORPUS=1 go test -run TestGenerateCorpus -count=1 ./internal/notification

// Gitea/Forgejo -> Telegram notification bot.
//
// Startup order: auth server -> holidays preload -> bot launch
// (async, fatal on error) -> setMyCommands -> notification loop.
// Shutdown closes the auth HTTP server via http.Server.Shutdown.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hg/gitea-telegram/internal/auth"
	"github.com/hg/gitea-telegram/internal/bot"
	"github.com/hg/gitea-telegram/internal/config"
	"github.com/hg/gitea-telegram/internal/gitea"
	"github.com/hg/gitea-telegram/internal/store"
	"github.com/hg/gitea-telegram/internal/telegram"
	"github.com/hg/gitea-telegram/internal/timeoff"
)

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := store.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("could not connect to database: %w", err)
	}

	database := store.New(pool, cfg.AllowedUsernames)
	telegramBot := telegram.NewBot(cfg.TelegramToken, nil, "")
	giteaClient := gitea.NewClient(cfg.GiteaURL, cfg.GiteaToken)
	schedule := timeoff.NewSchedule(cfg.TimeOff)
	app := bot.New(bot.Config{
		GiteaURL:                cfg.GiteaURL,
		GiteaAuthBasic:          cfg.GiteaAuthBasic,
		AllowedUsernames:        cfg.AllowedUsernames,
		OAuthStartURL:           cfg.OAuthStartURL,
		NotificationCheckPeriod: cfg.NotificationCheckPeriod,
		Messages:                cfg.Messages,
	}, database, telegramBot, giteaClient, schedule)

	authServer := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.WebServerPort),
		Handler: auth.NewHandler(auth.Config{
			GiteaURL:     cfg.GiteaURL,
			ClientID:     cfg.OAuthClientID,
			ClientSecret: cfg.OAuthClientSecret,
			StateSecret:  cfg.OAuthStateSecret,
			RedirectURL:  cfg.OAuthRedirectURL,
		}, cfg.Messages, giteaClient, app.SubscribeUser, app.ChatMessages),
	}
	// Bind before starting any workers so a port conflict fails startup directly.
	listener, err := net.Listen("tcp", authServer.Addr)
	if err != nil {
		return fmt.Errorf("could not listen for auth requests: %w", err)
	}
	authDone := make(chan error, 1)
	go func() {
		err := authServer.Serve(listener)
		if err == http.ErrServerClosed {
			err = nil
		}
		if err != nil {
			slog.Error("auth server failed", "error", err)
			stop()
		}
		authDone <- err
	}()

	schedule.LoadAndRefresh(ctx)

	// bot.Launch resolves only after long polling stops, so accepting
	// it here would prevent the notification loop below from ever
	// starting. Fire and forget, but fail loudly on launch errors
	// (e.g. an invalid token or a polling conflict).
	telegramDone := make(chan error, 1)
	go func() {
		err := telegramBot.Launch(ctx)
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			err = nil
		}
		if err != nil {
			slog.Error("could not launch telegram bot", "error", err)
		}
		stop()
		telegramDone <- err
	}()

	app.RegisterCommands(ctx)

	notificationsDone := make(chan struct{})
	go func() {
		defer close(notificationsDone)
		app.PollNotifications(ctx)
	}()

	slog.Info("application started")

	// Launch returns after polling and in-flight handlers have stopped.
	telegramErr := <-telegramDone

	slog.Info("stopping auth server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := authServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("could not shut down auth server", "error", err)
	}
	authErr := <-authDone
	<-notificationsDone
	slog.Info("stopping pg pool")
	if authErr != nil {
		return authErr
	}
	return telegramErr
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(-1)
	}
}
