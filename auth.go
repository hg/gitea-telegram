package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hg/gitea-telegram/internal/gitea"
)

func sendText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(text))
}

func (a *App) startAuthHandler(w http.ResponseWriter, r *http.Request, chatIDParam string) {
	chatID, err := strconv.ParseInt(chatIDParam, 10, 64)
	if err != nil || chatID == 0 {
		sendText(w, http.StatusBadRequest, a.cfg.Messages.InvalidChatID)
		return
	}
	q := url.Values{
		"client_id":     {a.cfg.OAuthClientID},
		"redirect_uri":  {a.cfg.OAuthRedirectURL},
		"response_type": {"code"},
		"state":         {createState(chatID, a.cfg.OAuthStateSecret, time.Now())},
	}
	w.Header().Set("Location", fmt.Sprintf("%slogin/oauth/authorize?%s", a.cfg.GiteaURL, q.Encode()))
	w.WriteHeader(http.StatusFound)
}

func (a *App) loginAuthHandler(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		sendText(w, http.StatusBadRequest, a.cfg.Messages.GiteaCodeEmpty)
		return
	}
	chatID, ok := getChatIDFromState(state, a.cfg.OAuthStateSecret, time.Now())
	if !ok {
		sendText(w, http.StatusBadRequest, a.cfg.Messages.InvalidChatID)
		return
	}
	resp, err := a.gitea.OAuthToken(r.Context(), gitea.OAuthTokenRequest{
		ClientID:     a.cfg.OAuthClientID,
		ClientSecret: a.cfg.OAuthClientSecret,
		RedirectURI:  a.cfg.OAuthRedirectURL,
		GrantType:    "authorization_code",
		Code:         code,
	})
	if err != nil {
		slog.Error("could not exchange oauth code for token", "error", err)
		sendText(w, http.StatusInternalServerError, a.cfg.Messages.GiteaAuthFailed)
		return
	}
	if resp.AccessToken == "" {
		sendText(w, http.StatusInternalServerError, a.cfg.Messages.GiteaAuthFailed)
		return
	}
	if err := a.subscribeUser(r.Context(), resp.AccessToken, chatID); err != nil {
		slog.Error("could not subscribe user", "error", err)
		sendText(w, http.StatusInternalServerError, a.cfg.Messages.RequestFailed)
		return
	}
	w.Header().Set("Location", a.cfg.GiteaURL)
	w.WriteHeader(http.StatusFound)
}

// authHandler routes the two auth endpoints, tolerating a trailing
// slash as the previous routing did.
func (a *App) authHandler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimRight(r.URL.Path, "/")
	if path == "" {
		path = "/"
	}
	if r.Method == http.MethodGet && path == "/telegram-notifications/login" {
		a.loginAuthHandler(w, r)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/telegram-notifications/start/") {
		chatParam := strings.TrimPrefix(path, "/telegram-notifications/start/")
		if chatParam != "" && !strings.Contains(chatParam, "/") {
			a.startAuthHandler(w, r, chatParam)
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(a.cfg.Messages.NotFoundPage))
}

func (a *App) newAuthServer() *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/", http.HandlerFunc(a.authHandler))
	return &http.Server{
		Addr:    fmt.Sprintf(":%d", a.cfg.WebServerPort),
		Handler: mux,
	}
}
