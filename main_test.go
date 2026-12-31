package main

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"testing"

	"github.com/hg/gitea-telegram/internal/testkit"
)

func TestMain(m *testing.M) { testkit.RunPostgresTests(m) }

func TestRunReportsAuthPortAlreadyInUse(t *testing.T) {
	_, db := testkit.NewDB(t, "schema.sql")
	// Hold the port throughout the test, so the failure cannot depend on
	// another process winning a race to bind a recently released port.
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	t.Chdir(t.TempDir())
	t.Setenv("BOT_LANGUAGE", "ru")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("HOLIDAY_COUNTRY", "kz")
	t.Setenv("HOLIDAY_CALENDAR_ID", "")
	t.Setenv("HOLIDAY_TIMEZONE", "Asia/Almaty")
	t.Setenv("WORK_DAYS", "mon,tue,wed,thu,fri")
	t.Setenv("WORK_START", "08:00")
	t.Setenv("WORK_END", "19:00")
	t.Setenv("DB_PASS", "")
	t.Setenv("NOTIFICATION_CHECK_PERIOD", "5000")
	t.Setenv("GITEA_URL", "https://gitea.test/")
	t.Setenv("OAUTH_STATE_SECRET", "test-secret")
	t.Setenv("TELEGRAM_TOKEN", "TESTTOKEN")
	t.Setenv("ALLOWED_GITEA_USERNAMES", "alice")
	t.Setenv("DB_HOST", db.Host)
	t.Setenv("DB_PORT", strconv.Itoa(db.Port))
	t.Setenv("DB_NAME", db.Name)
	t.Setenv("DB_USER", db.User)
	t.Setenv("WEB_SERVER_PORT", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = testkit.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		t.Errorf("unexpected startup HTTP request: %s", req.URL.Host)
		return nil, errors.New("startup should fail before making HTTP requests")
	})

	if err := run(); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("run() = %v, want address already in use", err)
	}
}
