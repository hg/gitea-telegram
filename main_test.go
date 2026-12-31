package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/hg/gitea-telegram/internal/telegram"
)

func TestRunReportsAuthPortAlreadyInUse(t *testing.T) {
	_, db := newTestStore(t, nil)
	// Hold the port throughout the test, so the failure cannot depend on
	// another process winning a race to bind a recently released port.
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	isolatedConfigEnv(t)
	t.Setenv("GITEA_URL", "https://gitea.test/")
	t.Setenv("OAUTH_STATE_SECRET", "test-secret")
	t.Setenv("TELEGRAM_TOKEN", "TESTTOKEN")
	t.Setenv("ALLOWED_GITEA_USERNAMES", "alice")
	t.Setenv("DB_HOST", db.DBHost)
	t.Setenv("DB_PORT", strconv.Itoa(db.DBPort))
	t.Setenv("DB_NAME", db.DBName)
	t.Setenv("DB_USER", db.DBUser)
	t.Setenv("WEB_SERVER_PORT", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	telegram := &fakeTelegram{responder: func(call recordedCall) apiReply {
		switch call.Method {
		case "getMe":
			return apiReply{Result: map[string]any{"id": 1, "username": "test_bot"}}
		case "setMyCommands", "deleteWebhook":
			return apiReply{Result: true}
		case "getUpdates":
			return apiReply{Result: []telegram.Update{}}
		default:
			t.Errorf("unexpected Telegram request: %s", call.URL)
			return apiReply{Code: 400}
		}
	}}
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		if req.URL.Host != "api.telegram.org" || !strings.HasPrefix(req.URL.Path, "/botTESTTOKEN/") {
			return nil, errors.New("unexpected HTTP endpoint")
		}
		if strings.HasSuffix(req.URL.Path, "/getUpdates") {
			var params map[string]any
			if err := json.NewDecoder(req.Body).Decode(&params); err != nil {
				return nil, err
			}
			if params["limit"] == nil {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			result := httptest.NewRecorder()
			_, _ = result.WriteString(`{"ok":true,"result":[]}`)
			return result.Result(), nil
		}
		result := httptest.NewRecorder()
		telegram.handler(result, req)
		return result.Result(), nil
	})

	if err := run(); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("run() = %v, want address already in use", err)
	}
}
