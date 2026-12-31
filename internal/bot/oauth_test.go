package bot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hg/gitea-telegram/internal/auth"
	tg "github.com/hg/gitea-telegram/internal/telegram"
	"github.com/hg/gitea-telegram/internal/testkit"
)

func TestOAuthSubscription(t *testing.T) {
	t.Parallel()
	const token = "new-token-12345678"
	for _, tc := range []struct {
		name          string
		existing      bool
		allowed       []string
		mintToken     bool
		language      string
		giteaLanguage string
		notification  string
	}{
		{"subscribe in Telegram language when Gitea language is missing", false, []string{"alice"}, true, "en-GB", "", "You're subscribed to notifications for `Alice`."},
		{"subscribe in Gitea profile language", false, []string{"alice"}, true, "", "en-US", "You're subscribed to notifications for `Alice`."},
		{"renew token and keep existing settings", true, []string{"alice"}, true, "", "", "Вы подписаны на уведомления пользователя `Alice`."},
		{"reject user outside allowlist", false, []string{"bob"}, false, "", "", "Пользователь не найден."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, telegram, gitea := newTestApp(t, tc.allowed, testkit.TelegramOK(), func(req testkit.GiteaRequest) testkit.GiteaReply {
				switch req.Path {
				case "/login/oauth/access_token":
					return testkit.GiteaJSON(200, map[string]string{"access_token": "oauth-access"})
				case "/api/v1/user":
					return testkit.GiteaJSON(200, map[string]any{"id": 1, "login": "Alice", "language": tc.giteaLanguage})
				case "/api/v1/users/Alice/tokens":
					return testkit.GiteaJSON(201, map[string]string{"sha1": token})
				}
				return testkit.GiteaReply{Status: 404}
			})
			testkit.SeedBasic(t, app.pool)
			testkit.Exec(t, app.pool, `INSERT INTO public.access_token(uid, token_last_eight)
				VALUES (900, '12345678'), (900, '87654321')`)
			if tc.existing {
				testkit.Exec(t, app.pool, `INSERT INTO telegram.subscription(user_id, chat_id, notify_always)
					VALUES (1, $1, FALSE)`, testkit.ChatID)
				testkit.Exec(t, app.pool, `INSERT INTO telegram.token(user_id, token) VALUES (1, 'revoked-token')`)
			}
			authCfg := auth.Config{
				GiteaURL: app.cfg.GiteaURL, ClientID: "cid", ClientSecret: "csecret", StateSecret: "state-secret",
				RedirectURL: app.cfg.GiteaURL + auth.LoginPath,
			}
			handler := auth.NewHandler(authCfg, app.cfg.Messages, app.gitea, app.SubscribeUser, app.ChatMessages)

			update := testkit.TextUpdate("/subscribe", 1)
			update.Message.From = &tg.User{ID: testkit.ChatID, LanguageCode: tc.language}
			app.bot.HandleUpdate(t.Context(), update)
			messages := methodCalls(telegram, "sendMessage")
			startPath := "/telegram-notifications/start/" + strconv.FormatInt(testkit.ChatID, 10)
			if len(messages) != 1 || messages[0].Params["parse_mode"] != "Markdown" {
				t.Fatalf("subscription instructions = %+v", messages)
			}
			text, _ := messages[0].Params["text"].(string)
			if !strings.Contains(text, "]("+strings.TrimSuffix(app.cfg.GiteaURL, "/")+startPath+")") {
				t.Fatalf("missing subscription link for chat %d in %q", testkit.ChatID, text)
			}
			if tc.language != "" && !strings.HasPrefix(text, "To subscribe to notifications,") {
				t.Errorf("expected English subscription instructions, got %q", text)
			}
			start := httptest.NewRecorder()
			handler.ServeHTTP(start, httptest.NewRequest(http.MethodGet, startPath, nil))
			authorize, err := url.Parse(start.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			q := authorize.Query()
			if start.Code != http.StatusFound || authorize.Path != "/login/oauth/authorize" ||
				authorize.Scheme+"://"+authorize.Host+"/" != app.cfg.GiteaURL ||
				q.Get("client_id") != "cid" || q.Get("redirect_uri") != authCfg.RedirectURL ||
				q.Get("response_type") != "code" || q.Get("state") == "" {
				t.Fatalf("OAuth redirect: status=%d location=%s", start.Code, authorize)
			}

			if tc.language != "" {
				denied := httptest.NewRecorder()
				callback := "/telegram-notifications/login?state=" + url.QueryEscape(q.Get("state"))
				handler.ServeHTTP(denied, httptest.NewRequest(http.MethodGet, callback, nil))
				if denied.Code != http.StatusBadRequest || denied.Body.String() != "Allow the app to access your Gitea account." {
					t.Errorf("OAuth denial: status=%d body=%q", denied.Code, denied.Body)
				}
			}

			login := httptest.NewRecorder()
			callback := "/telegram-notifications/login?code=grant&state=" + url.QueryEscape(q.Get("state"))
			handler.ServeHTTP(login, httptest.NewRequest(http.MethodGet, callback, nil))
			if login.Code != http.StatusFound || login.Header().Get("Location") != app.cfg.GiteaURL {
				t.Fatalf("OAuth callback: status=%d location=%q body=%q", login.Code, login.Header().Get("Location"), login.Body)
			}
			messages = methodCalls(telegram, "sendMessage")
			if len(messages) != 2 || messages[1].Params["text"] != tc.notification ||
				messages[1].Params["chat_id"] != float64(testkit.ChatID) {
				t.Errorf("OAuth result messages = %+v", messages)
			}

			subscriptions, err := app.store.FindSubscriptions(t.Context(), testkit.ChatID)
			if err != nil {
				t.Fatal(err)
			}
			user, found, err := app.store.GetUser(t.Context(), 1)
			if err != nil || !found {
				t.Fatalf("Gitea account lookup: found=%v err=%v", found, err)
			}
			calls := gitea.Calls()
			if len(calls) < 2 || calls[0].Method != http.MethodPost || calls[0].Path != "/login/oauth/access_token" ||
				calls[1].Method != http.MethodGet || calls[1].Path != "/api/v1/user" || calls[1].Auth != "bearer oauth-access" {
				t.Fatalf("OAuth exchange requests = %+v", calls)
			}
			var exchange map[string]string
			if err := json.Unmarshal(calls[0].Body, &exchange); err != nil || exchange["code"] != "grant" ||
				exchange["client_id"] != "cid" || exchange["client_secret"] != "csecret" ||
				exchange["redirect_uri"] != authCfg.RedirectURL || exchange["grant_type"] != "authorization_code" {
				t.Errorf("OAuth exchange payload = %s, err=%v", calls[0].Body, err)
			}
			if !tc.mintToken {
				if len(calls) != 2 || len(subscriptions) != 0 || user.Token != nil {
					t.Errorf("denied user: calls=%+v subscriptions=%+v token=%q", calls, subscriptions, user.TokenStr())
				}
				return
			}
			if len(subscriptions) != 1 || subscriptions[0].UserID != 1 || subscriptions[0].NotifyAlways != !tc.existing {
				t.Errorf("subscriptions = %+v", subscriptions)
			}
			if user.TokenStr() != token {
				t.Errorf("stored token = %q, want %q", user.TokenStr(), token)
			}
			if len(calls) != 3 || calls[2].Method != http.MethodPost || calls[2].Path != "/api/v1/users/Alice/tokens" || calls[2].Auth != "basic basiccreds" {
				t.Fatalf("token creation requests = %+v", calls)
			}
			var request struct {
				Name   string   `json:"name"`
				Scopes []string `json:"scopes"`
			}
			if err := json.Unmarshal(calls[2].Body, &request); err != nil ||
				!strings.HasPrefix(request.Name, "telegram-notifications-") || !slices.Equal(request.Scopes, []string{"write:issue"}) {
				t.Errorf("token creation payload = %s, err=%v", calls[2].Body, err)
			}
			for suffix, want := range map[string]int{"12345678": 1, "87654321": 900} {
				var uid int
				err := app.pool.QueryRow(t.Context(), `SELECT uid FROM public.access_token WHERE token_last_eight=$1`, suffix).Scan(&uid)
				if err != nil || uid != want {
					t.Errorf("token owner for %s = %d, err=%v; want %d", suffix, uid, err, want)
				}
			}
		})
	}
}
