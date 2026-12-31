package bot

import (
	"net/http"
	"testing"
	"time"

	"github.com/hg/gitea-telegram/internal/auth"
	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/store"
	"github.com/hg/gitea-telegram/internal/testkit"
	"github.com/hg/gitea-telegram/internal/timeoff"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMain(m *testing.M) { testkit.RunPostgresTests(m) }

type testApp struct {
	*Bot
	pool *pgxpool.Pool
}

func newTestApp(t *testing.T, allowed []string,
	tgResponder func(testkit.TelegramCall) testkit.TelegramReply,
	giteaResponder func(testkit.GiteaRequest) testkit.GiteaReply) (*testApp, *testkit.Telegram, *testkit.Gitea) {
	t.Helper()
	pool, _ := testkit.NewDB(t, "../../schema.sql")
	app, telegram, gitea := newHTTPTestApp(t, store.New(pool, allowed), allowed, tgResponder, giteaResponder)
	return &testApp{Bot: app, pool: pool}, telegram, gitea
}

func newHTTPTestApp(t *testing.T, db *store.Store, allowed []string,
	tgResponder func(testkit.TelegramCall) testkit.TelegramReply,
	giteaResponder func(testkit.GiteaRequest) testkit.GiteaReply) (*Bot, *testkit.Telegram, *testkit.Gitea) {
	t.Helper()
	if giteaResponder == nil {
		giteaResponder = func(testkit.GiteaRequest) testkit.GiteaReply {
			return testkit.GiteaReply{Status: http.StatusNotFound}
		}
	}
	messages, err := localization.Load("")
	if err != nil {
		t.Fatal(err)
	}
	telegramBot, fakeTelegram := testkit.NewTelegramBot(t, tgResponder)
	giteaClient, fakeGitea, giteaServer := testkit.NewGitea(t, giteaResponder)
	giteaURL := giteaServer.URL + "/"
	schedule := timeoff.NewSchedule(timeoff.Config{
		Location:  time.UTC,
		Workdays:  [7]bool{true, true, true, true, true, true, true},
		EndMinute: 24 * 60,
	})
	app := New(Config{
		GiteaURL:         giteaURL,
		GiteaAuthBasic:   "basiccreds",
		AllowedUsernames: allowed,
		OAuthStartURL:    giteaURL + auth.StartPath,
		Messages:         messages,
	}, db, telegramBot, giteaClient, schedule)
	return app, fakeTelegram, fakeGitea
}
