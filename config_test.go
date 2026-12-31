package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func isolatedConfigEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for _, key := range []string{
		"GITEA_URL", "TELEGRAM_TOKEN", "OAUTH_CLIENT_ID", "OAUTH_CLIENT_SECRET",
		"OAUTH_STATE_SECRET", "WEB_SERVER_PORT", "NOTIFICATION_CHECK_PERIOD",
		"DB_HOST", "DB_PORT", "DB_NAME", "DB_USER", "DB_PASS", "GITEA_TOKEN",
		"GITEA_AUTH_BASIC", "GOOGLE_API_KEY", "ALLOWED_GITEA_USERNAMES", "NODE_ENV",
		"BOT_LANGUAGE",
	} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoadConfigPrecedence(t *testing.T) {
	dir := isolatedConfigEnv(t)
	for file, content := range map[string]string{
		".env": "# defaults\nGITEA_URL=https://template.invalid/\nDB_HOST=template-db\nDB_PORT=5432\nNOTIFICATION_CHECK_PERIOD=2500\n",
		".env.local": "GITEA_URL='https://gitea.test/sub'\nDB_HOST=local-db\nDB_PORT=5433\n" +
			"NODE_ENV=development\nOAUTH_STATE_SECRET=\"test-secret\"\nALLOWED_GITEA_USERNAMES= Alice , , BOB\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DB_PORT", "25432")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBHost != "local-db" || cfg.DBPort != 25432 || cfg.NotificationCheckPeriod != 2500*time.Millisecond {
		t.Errorf("host=%q port=%d poll period=%v", cfg.DBHost, cfg.DBPort, cfg.NotificationCheckPeriod)
	}
	if cfg.GiteaURL != "https://gitea.test/sub/" ||
		cfg.OAuthStartURL != "https://gitea.test/sub/telegram-notifications/start" ||
		cfg.OAuthRedirectURL != "https://gitea.test/sub/telegram-notifications/login" {
		t.Errorf("Gitea URL=%q OAuth start=%q redirect=%q", cfg.GiteaURL, cfg.OAuthStartURL, cfg.OAuthRedirectURL)
	}
	if !slices.Equal(cfg.AllowedUsernames, []string{"alice", "bob"}) {
		t.Errorf("allowlist = %v, want [alice bob]", cfg.AllowedUsernames)
	}
	if cfg.OAuthStateSecret != "test-secret" {
		t.Error("OAuth state secret did not load from the quoted .env.local value")
	}
	if cfg.Messages != &russian {
		t.Error("default message catalog is not Russian")
	}
}

func TestLoadConfigMessageLanguage(t *testing.T) {
	isolatedConfigEnv(t)
	t.Setenv("GITEA_URL", "https://gitea.test/")
	t.Setenv("NODE_ENV", "production")
	t.Setenv("OAUTH_STATE_SECRET", "test-secret")
	t.Setenv("BOT_LANGUAGE", "ru")
	if cfg, err := loadConfig(); err != nil || cfg.Messages != &russian {
		t.Fatalf("loading Russian catalog: %v", err)
	}
	t.Setenv("BOT_LANGUAGE", "en")
	if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "BOT_LANGUAGE") {
		t.Fatalf("error = %v, want unsupported language rejection", err)
	}
}

func TestLoadConfigRequiresAllowlistOutsideProduction(t *testing.T) {
	for _, tc := range []struct {
		name, env, allow string
		want             []string
		rejected         bool
	}{
		{"production can notify all users", "production", "", nil, false},
		{"production can restrict delivery", "production", "Alice", []string{"alice"}, false},
		{"development without allowlist", "development", "", nil, true},
		{"development with blank entries", "development", " , , ", nil, true},
		{"unset environment without allowlist", "", "", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolatedConfigEnv(t)
			t.Setenv("GITEA_URL", "https://gitea.test/")
			t.Setenv("OAUTH_STATE_SECRET", "test-secret")
			t.Setenv("NODE_ENV", tc.env)
			t.Setenv("ALLOWED_GITEA_USERNAMES", tc.allow)
			cfg, err := loadConfig()
			if tc.rejected {
				if err == nil || !strings.Contains(err.Error(), "ALLOWED_GITEA_USERNAMES") {
					t.Fatalf("error = %v, want allowlist rejection", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.AllowedUsernames, tc.want) || (tc.want == nil && cfg.AllowedUsernames != nil) {
				t.Errorf("allowlist = %#v, want %#v", cfg.AllowedUsernames, tc.want)
			}
		})
	}
}

func TestLoadConfigRejectsMissingOAuthStateSecret(t *testing.T) {
	isolatedConfigEnv(t)
	t.Setenv("GITEA_URL", "https://gitea.test/")
	t.Setenv("NODE_ENV", "production")
	t.Setenv("OAUTH_STATE_SECRET", "   ")
	if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "OAUTH_STATE_SECRET") {
		t.Fatalf("error = %v, want missing OAuth state secret rejection", err)
	}
}
