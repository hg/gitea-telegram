package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/timeoff"
)

// Config holds all runtime configuration. Env var names are fixed;
// precedence is process env > .env.local > .env.
type Config struct {
	GiteaURL string // always ends with "/"

	TelegramToken string
	Messages      *localization.Catalog

	OAuthClientID     string
	OAuthClientSecret string
	OAuthStateSecret  string
	OAuthStartURL     string
	OAuthRedirectURL  string
	WebServerPort     int

	NotificationCheckPeriod time.Duration

	DBHost string
	DBPort int
	DBName string
	DBUser string
	DBPass string

	GiteaToken     string // service token (attachment downloads)
	GiteaAuthBasic string // base64 user:pass, mints per-user tokens

	TimeOff timeoff.Config

	// AllowedUsernames is nil when empty + production (all users).
	// Non-nil restricts notifications/subscriptions to that list.
	AllowedUsernames []string
}

// parseAllowedGiteaUsernames implements the allowlist rule:
// a non-empty comma-separated list (trimmed, lowercased) wins; empty
// means "all users" only in production, otherwise it is a fatal error.
func parseAllowedGiteaUsernames(raw, nodeEnv string) ([]string, error) {
	var names []string
	for _, name := range strings.Split(raw, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		return names, nil
	}
	if nodeEnv == "production" {
		return nil, nil
	}
	return nil, fmt.Errorf("ALLOWED_GITEA_USERNAMES is empty and NODE_ENV != production")
}

func allowedContains(list []string, lowerName string) bool {
	for _, n := range list {
		if n == lowerName {
			return true
		}
	}
	return false
}

// envInt is lenient like `Number(...) || def`:
// missing, empty, non-numeric or zero values fall back to def.
func envInt(raw string, def int) int {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || f == 0 {
		return def
	}
	return int(f)
}

func normalizeGiteaURL(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("GITEA_URL is empty")
	}
	if _, err := url.Parse(raw); err != nil {
		return "", fmt.Errorf("GITEA_URL: %w", err)
	}
	if !strings.HasSuffix(raw, "/") {
		raw += "/"
	}
	return raw, nil
}

func loadConfig() (*Config, error) {
	if err := loadEnvFiles("."); err != nil {
		return nil, err
	}
	giteaURL, err := normalizeGiteaURL(os.Getenv("GITEA_URL"))
	if err != nil {
		return nil, err
	}
	nodeEnv := os.Getenv("NODE_ENV")
	allowed, err := parseAllowedGiteaUsernames(os.Getenv("ALLOWED_GITEA_USERNAMES"), nodeEnv)
	if err != nil {
		return nil, err
	}
	// The state secret keys the OAuth state HMAC (auth.go); empty would
	// make states forgeable by anyone, so refuse to start without it.
	if strings.TrimSpace(os.Getenv("OAUTH_STATE_SECRET")) == "" {
		return nil, fmt.Errorf("OAUTH_STATE_SECRET is empty")
	}
	messages, err := localization.Load(os.Getenv("BOT_LANGUAGE"))
	if err != nil {
		return nil, fmt.Errorf("BOT_LANGUAGE: %w", err)
	}
	offHours, err := loadTimeOffConfig(os.Getenv)
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		GiteaURL:                giteaURL,
		TelegramToken:           os.Getenv("TELEGRAM_TOKEN"),
		Messages:                messages,
		OAuthClientID:           os.Getenv("OAUTH_CLIENT_ID"),
		OAuthClientSecret:       os.Getenv("OAUTH_CLIENT_SECRET"),
		OAuthStateSecret:        os.Getenv("OAUTH_STATE_SECRET"),
		OAuthStartURL:           giteaURL + "telegram-notifications/start",
		OAuthRedirectURL:        giteaURL + "telegram-notifications/login",
		WebServerPort:           envInt(os.Getenv("WEB_SERVER_PORT"), 3000),
		NotificationCheckPeriod: time.Duration(envInt(os.Getenv("NOTIFICATION_CHECK_PERIOD"), 10000)) * time.Millisecond,
		DBHost:                  getenvDefault("DB_HOST", "localhost"),
		DBPort:                  envInt(os.Getenv("DB_PORT"), 5432),
		DBName:                  os.Getenv("DB_NAME"),
		DBUser:                  os.Getenv("DB_USER"),
		DBPass:                  os.Getenv("DB_PASS"),
		GiteaToken:              os.Getenv("GITEA_TOKEN"),
		GiteaAuthBasic:          os.Getenv("GITEA_AUTH_BASIC"),
		TimeOff:                 offHours,
		AllowedUsernames:        allowed,
	}
	return cfg, nil
}

func getenvDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// loadEnvFiles loads .env.local then .env from dir (in that order, so
// local values win), mirroring process.loadEnvFile: variables already
// present in the process environment are never overridden, and
// missing files are ignored.
func loadEnvFiles(dir string) error {
	present := make(map[string]bool)
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		present[k] = true
	}
	for _, name := range []string{".env.local", ".env"} {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		for key, value := range parseEnvContent(string(data)) {
			if present[key] {
				continue
			}
			present[key] = true
			_ = os.Setenv(key, value)
		}
	}
	return nil
}

func parseEnvContent(content string) map[string]string {
	out := make(map[string]string)
	// Keep first occurrence semantics handled by caller via present map;
	// within one file the first occurrence wins in dotenv, so only set
	// when absent here too.
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}
		if _, exists := out[key]; !exists {
			out[key] = value
		}
	}
	return out
}
