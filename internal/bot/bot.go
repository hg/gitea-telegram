// Package bot coordinates the Telegram workflows backed by Gitea and Postgres.
package bot

import (
	"time"

	"github.com/hg/gitea-telegram/internal/gitea"
	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/store"
	"github.com/hg/gitea-telegram/internal/telegram"
	"github.com/hg/gitea-telegram/internal/timeoff"
)

type Config struct {
	GiteaURL                string
	GiteaAuthBasic          string
	AllowedUsernames        []string
	OAuthStartURL           string
	NotificationCheckPeriod time.Duration
	Messages                *localization.Catalog
}

type Bot struct {
	cfg     Config
	store   *store.Store
	bot     *telegram.Bot
	gitea   *gitea.Client
	timeOff *timeoff.Schedule
}

func New(cfg Config, db *store.Store, telegramBot *telegram.Bot, giteaClient *gitea.Client, schedule *timeoff.Schedule) *Bot {
	b := &Bot{cfg: cfg, store: db, bot: telegramBot, gitea: giteaClient, timeOff: schedule}
	b.registerHandlers()
	return b
}
