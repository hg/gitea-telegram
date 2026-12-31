package main

import (
	"net/http"
	"testing"

	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/store"
	"github.com/hg/gitea-telegram/internal/timeoff"
	"github.com/jackc/pgx/v5/pgxpool"
)

type testApp struct {
	*App
	pool *pgxpool.Pool
}

func defaultMessages(t *testing.T) *localization.Catalog {
	t.Helper()
	messages, err := localization.Load("")
	if err != nil {
		t.Fatal(err)
	}
	return messages
}

// newTestApp wires an App to the throwaway Postgres database and to fake
// Gitea/Telegram HTTP servers.
func newTestApp(t *testing.T, allowed []string,
	tgResponder func(recordedCall) apiReply,
	giteaResponder func(recordedGiteaRequest) giteaReply) (*testApp, *fakeTelegram, *fakeGitea) {
	t.Helper()
	pool, cfg := newTestDB(t)
	cfg.AllowedUsernames = allowed
	app, telegram, gitea := newHTTPTestApp(t, cfg, tgResponder, giteaResponder)
	app.store = store.New(pool, cfg.AllowedUsernames)
	return &testApp{App: app, pool: pool}, telegram, gitea
}

func newHTTPTestApp(t *testing.T, cfg *Config,
	tgResponder func(recordedCall) apiReply,
	giteaResponder func(recordedGiteaRequest) giteaReply) (*App, *fakeTelegram, *fakeGitea) {
	t.Helper()
	if giteaResponder == nil {
		giteaResponder = func(recordedGiteaRequest) giteaReply {
			return giteaReply{Status: http.StatusNotFound}
		}
	}
	cfg.GiteaToken = "svc-token"
	cfg.Messages = defaultMessages(t)
	cfg.GiteaAuthBasic = "basiccreds"
	cfg.OAuthClientID = "cid"
	cfg.OAuthClientSecret = "csecret"
	cfg.OAuthStateSecret = "state-secret"
	bot, fakeTG := makeBot(t, tgResponder)
	gitea, fakeGitea, giteaSrv := newFakeGitea(t, giteaResponder)
	cfg.GiteaURL = giteaSrv.URL + "/"
	cfg.OAuthStartURL = cfg.GiteaURL + "telegram-notifications/start"
	cfg.OAuthRedirectURL = cfg.GiteaURL + "telegram-notifications/login"
	offHours, err := loadTimeOffConfig(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		cfg:     cfg,
		bot:     bot,
		gitea:   gitea,
		timeOff: timeoff.NewSchedule(offHours),
	}
	return app, fakeTG, fakeGitea
}

func tgOK() func(recordedCall) apiReply {
	return func(call recordedCall) apiReply {
		switch call.Method {
		case "sendMessage", "editMessageText":
			return msgResult(50)
		case "sendPhoto", "sendDocument":
			return msgResult(51)
		case "sendMediaGroup":
			return apiReply{Result: []map[string]any{
				{"message_id": 51, "chat": map[string]any{"id": fakeChatID, "type": "private"}},
			}}
		case "answerCallbackQuery":
			return apiReply{Result: true}
		default:
			return apiReply{Code: http.StatusBadRequest, Desc: "unexpected Telegram method: " + call.Method}
		}
	}
}
