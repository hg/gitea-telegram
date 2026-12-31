package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/hg/gitea-telegram/internal/gitea"
	"github.com/hg/gitea-telegram/internal/localization"
)

func TestOAuthRejectsInvalidRequestsBeforeExchange(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid request reached Gitea: %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer fake.Close()
	messages, err := localization.Load("")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{GiteaURL: fake.URL + "/", StateSecret: "state-secret"}
	handler := NewHandler(cfg, messages, gitea.NewClient(cfg.GiteaURL, "svc-token"), func(context.Context, string, int64) error {
		t.Error("invalid request tried to subscribe a user")
		return nil
	}, func(int64) *localization.Catalog { return messages })
	expired := manualState(1, time.Now().Add(-time.Hour).Unix(), cfg.StateSecret)
	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"wrong endpoint", "/telegram-notifications/start/1/2", 404},
		{"invalid chat ID", "/telegram-notifications/start/abc", 400},
		{"missing state", "/telegram-notifications/login?code=grant", 400},
		{"invalid state", "/telegram-notifications/login?code=grant&state=bad", 400},
		{"expired state", "/telegram-notifications/login?code=grant&state=" + url.QueryEscape(expired), 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != tc.status {
				t.Errorf("status = %d, want %d; body=%q", rec.Code, tc.status, rec.Body)
			}
		})
	}
}
