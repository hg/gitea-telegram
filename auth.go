package main

// Browser-facing auth server: /telegram-notifications/start/{chatID}
// redirects to Gitea OAuth; /telegram-notifications/login exchanges
// the code and completes the subscription.
//
// The OAuth state format is fixed — base64(JSON{"id":chatId,
// "ts":expiryUnix}) + ":" + base64(HMAC-SHA256(secret, base64json)),
// 600s TTL — so a state issued by one build validates in another
// during dual-running.

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type authState struct {
	ID int64 `json:"id"`
	Ts int64 `json:"ts"`
}

func createState(chatID int64, secret string, now time.Time) string {
	end := now.Unix()
	if now.Nanosecond() > 0 {
		end++ // round up to the next whole second
	}
	end += 600
	raw, _ := json.Marshal(authState{ID: chatID, Ts: end})
	encoded := base64.StdEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(encoded))
	return encoded + ":" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func getChatIDFromState(stateStr, secret string, now time.Time) (int64, bool) {
	if stateStr == "" {
		slog.Error("invalid state: empty")
		return 0, false
	}
	parts := strings.Split(stateStr, ":")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		slog.Error("invalid state: json or hmac are empty")
		return 0, false
	}
	jsonBase64, hmacStr := parts[0], parts[1]

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(jsonBase64))
	validHmac := mac.Sum(nil)
	hmacBuf, err := base64.StdEncoding.DecodeString(hmacStr)
	if err != nil || len(validHmac) != len(hmacBuf) {
		slog.Error("invalid state: invalid hmac length")
		return 0, false
	}
	if subtle.ConstantTimeCompare(validHmac, hmacBuf) != 1 {
		slog.Error("invalid state: invalid hmac")
		return 0, false
	}
	raw, err := base64.StdEncoding.DecodeString(jsonBase64)
	if err != nil || len(raw) == 0 {
		slog.Error("invalid state: could not decode json")
		return 0, false
	}
	var state authState
	if err := json.Unmarshal(raw, &state); err != nil {
		slog.Error("invalid state: json parse failed", "error", err)
		return 0, false
	}
	if state.ID == 0 || state.Ts == 0 {
		slog.Error("invalid state: json.parse returned junk")
		return 0, false
	}
	if now.Unix() > state.Ts {
		slog.Error("invalid state: end of life reached")
		return 0, false
	}
	return state.ID, true
}

func sendText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(text))
}

func (a *App) startAuthHandler(w http.ResponseWriter, r *http.Request, chatIDParam string) {
	chatID, err := strconv.ParseInt(chatIDParam, 10, 64)
	if err != nil || chatID == 0 {
		sendText(w, http.StatusBadRequest, msgInvalidChatId)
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
		sendText(w, http.StatusBadRequest, msgGiteaCodeEmpty)
		return
	}
	chatID, ok := getChatIDFromState(state, a.cfg.OAuthStateSecret, time.Now())
	if !ok {
		sendText(w, http.StatusBadRequest, msgInvalidChatId)
		return
	}
	resp, err := a.gitea.OAuthToken(r.Context(), OAuthTokenRequest{
		ClientID:     a.cfg.OAuthClientID,
		ClientSecret: a.cfg.OAuthClientSecret,
		RedirectURI:  a.cfg.OAuthRedirectURL,
		GrantType:    "authorization_code",
		Code:         code,
	})
	if err != nil {
		slog.Error("could not exchange oauth code for token", "error", err)
		sendText(w, http.StatusInternalServerError, msgGiteaAuthFailed)
		return
	}
	if resp.AccessToken == "" {
		sendText(w, http.StatusInternalServerError, msgGiteaAuthFailed)
		return
	}
	if err := a.subscribeUser(r.Context(), resp.AccessToken, chatID); err != nil {
		slog.Error("could not subscribe user", "error", err)
		sendText(w, http.StatusInternalServerError, msgRequestFailed)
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
	_, _ = w.Write([]byte("Not Found"))
}

func (a *App) newAuthServer() *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/", http.HandlerFunc(a.authHandler))
	return &http.Server{
		Addr:    fmt.Sprintf(":%d", a.cfg.WebServerPort),
		Handler: mux,
	}
}
