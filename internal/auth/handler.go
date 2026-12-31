// Package auth serves the browser side of Gitea OAuth sign-up.
package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hg/gitea-telegram/internal/gitea"
	"github.com/hg/gitea-telegram/internal/localization"
)

const (
	StartPath = "telegram-notifications/start"
	LoginPath = "telegram-notifications/login"
)

type Config struct {
	GiteaURL     string
	ClientID     string
	ClientSecret string
	StateSecret  string
	RedirectURL  string
}

type handler struct {
	cfg          Config
	messages     *localization.Catalog
	gitea        *gitea.Client
	subscribe    func(context.Context, string, int64) error
	chatMessages func(int64) *localization.Catalog
}

func NewHandler(cfg Config, messages *localization.Catalog, client *gitea.Client, subscribe func(context.Context, string, int64) error, chatMessages func(int64) *localization.Catalog) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", &handler{cfg: cfg, messages: messages, gitea: client, subscribe: subscribe, chatMessages: chatMessages})
	return mux
}

func sendText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(text))
}

func (a *handler) start(w http.ResponseWriter, chatIDParam string) {
	chatID, err := strconv.ParseInt(chatIDParam, 10, 64)
	if err != nil || chatID == 0 {
		sendText(w, http.StatusBadRequest, a.messages.InvalidChatID)
		return
	}
	q := url.Values{
		"client_id":     {a.cfg.ClientID},
		"redirect_uri":  {a.cfg.RedirectURL},
		"response_type": {"code"},
		"state":         {createState(chatID, a.cfg.StateSecret, time.Now())},
	}
	w.Header().Set("Location", fmt.Sprintf("%slogin/oauth/authorize?%s", a.cfg.GiteaURL, q.Encode()))
	w.WriteHeader(http.StatusFound)
}

func (a *handler) login(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if state == "" {
		sendText(w, http.StatusBadRequest, a.messages.GiteaCodeEmpty)
		return
	}
	chatID, ok := getChatIDFromState(state, a.cfg.StateSecret, time.Now())
	if !ok && code != "" {
		sendText(w, http.StatusBadRequest, a.messages.InvalidChatID)
		return
	}
	messages := a.messages
	if ok {
		messages = a.chatMessages(chatID)
	}
	if code == "" {
		sendText(w, http.StatusBadRequest, messages.GiteaCodeEmpty)
		return
	}
	resp, err := a.gitea.OAuthToken(r.Context(), gitea.OAuthTokenRequest{
		ClientID:     a.cfg.ClientID,
		ClientSecret: a.cfg.ClientSecret,
		RedirectURI:  a.cfg.RedirectURL,
		GrantType:    "authorization_code",
		Code:         code,
	})
	if err != nil {
		slog.Error("could not exchange oauth code for token", "error", err)
		sendText(w, http.StatusInternalServerError, messages.GiteaAuthFailed)
		return
	}
	if resp.AccessToken == "" {
		sendText(w, http.StatusInternalServerError, messages.GiteaAuthFailed)
		return
	}
	if err := a.subscribe(r.Context(), resp.AccessToken, chatID); err != nil {
		slog.Error("could not subscribe user", "error", err)
		sendText(w, http.StatusInternalServerError, messages.RequestFailed)
		return
	}
	w.Header().Set("Location", a.cfg.GiteaURL)
	w.WriteHeader(http.StatusFound)
}

// ServeHTTP tolerates trailing slashes on the two OAuth endpoints.
func (a *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimRight(r.URL.Path, "/")
	if path == "" {
		path = "/"
	}
	if r.Method == http.MethodGet && path == "/"+LoginPath {
		a.login(w, r)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/"+StartPath+"/") {
		chatParam := strings.TrimPrefix(path, "/"+StartPath+"/")
		if chatParam != "" && !strings.Contains(chatParam, "/") {
			a.start(w, chatParam)
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(a.messages.NotFoundPage))
}
