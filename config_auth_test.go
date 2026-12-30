package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseAllowedUsernames(t *testing.T) {
	// Empty + production => nil (all users).
	got, err := parseAllowedGiteaUsernames("", "production")
	if err != nil || got != nil {
		t.Fatalf("prod empty: got=%v err=%v", got, err)
	}
	// Empty + non-production => fatal.
	if _, err := parseAllowedGiteaUsernames("", "development"); err == nil {
		t.Fatal("dev empty should be fatal")
	}
	if _, err := parseAllowedGiteaUsernames(" , ,", ""); err == nil {
		t.Fatal("blank list should be fatal outside production")
	}
	// Trimming / lowercasing / filtering.
	got, err = parseAllowedGiteaUsernames(" Telegram_Test ,ALICE,, ", "development")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "telegram_test" || got[1] != "alice" {
		t.Fatalf("parsed = %v", got)
	}
	// Non-empty list wins even in production.
	got, err = parseAllowedGiteaUsernames("alice", "production")
	if err != nil || len(got) != 1 || got[0] != "alice" {
		t.Fatalf("prod list: got=%v err=%v", got, err)
	}
}

func TestEnvIntLenient(t *testing.T) {
	cases := []struct {
		raw  string
		def  int
		want int
	}{
		{"", 3000, 3000},
		{"0", 3000, 3000},
		{"abc", 3000, 3000},
		{"8080", 3000, 8080},
		{" 5000 ", 10000, 5000},
		{"-5", 10000, -5},
	}
	for _, c := range cases {
		if got := envInt(c.raw, c.def); got != c.want {
			t.Errorf("envInt(%q,%d) = %d want %d", c.raw, c.def, got, c.want)
		}
	}
}

func TestNormalizeGiteaURL(t *testing.T) {
	u, _, err := normalizeGiteaURL("https://example.com")
	if err != nil || u != "https://example.com/" {
		t.Fatalf("got %q err %v", u, err)
	}
	u, _, err = normalizeGiteaURL("https://example.com/")
	if err != nil || u != "https://example.com/" {
		t.Fatalf("got %q err %v", u, err)
	}
	if _, _, err := normalizeGiteaURL(""); err == nil {
		t.Fatal("empty GITEA_URL should error")
	}
}

func TestLoadEnvFilesPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("BOT_TEST_A=from-env\nBOT_TEST_B=from-env\nBOT_TEST_C=from-env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("BOT_TEST_A=from-local\nBOT_TEST_B=from-local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOT_TEST_C", "from-process")
	t.Chdir(dir)
	for _, k := range []string{"BOT_TEST_A", "BOT_TEST_B"} {
		_ = os.Unsetenv(k)
	}
	if err := loadEnvFiles(dir); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("BOT_TEST_A"); got != "from-local" {
		t.Errorf(".env.local should win over .env: %q", got)
	}
	if got := os.Getenv("BOT_TEST_B"); got != "from-local" {
		t.Errorf("BOT_TEST_B = %q", got)
	}
	if got := os.Getenv("BOT_TEST_C"); got != "from-process" {
		t.Errorf("process env should win over files: %q", got)
	}
}

// Hand-built state in the wire format (interop check):
// base64(JSON) + ":" + base64(HMAC-SHA256(secret, base64json)).
func manualState(chatID, ts int64, secret string) string {
	jsonStr := `{"id":` + itoa64(chatID) + `,"ts":` + itoa64(ts) + `}`
	enc := base64.StdEncoding.EncodeToString([]byte(jsonStr))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(enc))
	return enc + ":" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestStateRoundTripAndInterop(t *testing.T) {
	secret := "test-secret"
	now := time.Unix(1_700_000_000, 500_000_000)

	// Go-created state verifies.
	state := createState(fakeChatID, secret, now)
	id, ok := getChatIDFromState(state, secret, now)
	if !ok || id != fakeChatID {
		t.Fatalf("round trip: id=%d ok=%v", id, ok)
	}
	// Hand-built wire-format state verifies.
	tsState := manualState(fakeChatID, now.Unix()+600, secret)
	id, ok = getChatIDFromState(tsState, secret, now)
	if !ok || id != fakeChatID {
		t.Fatalf("interop: id=%d ok=%v", id, ok)
	}
	// The payload JSON must use the exact field order/format:
	// decode the payload and compare byte-for-byte with the
	// expected `{"id":...,"ts":...}` (ts = ceil(now)+600).
	parts := split2(state)
	raw, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := `{"id":` + itoa64(fakeChatID) + `,"ts":` + itoa64(now.Unix()+1+600) + `}`
	if string(raw) != wantJSON {
		t.Fatalf("state JSON = %s want %s", raw, wantJSON)
	}
	// Negative (group) chat ids work.
	negState := manualState(-1001234567890, now.Unix()+600, secret)
	id, ok = getChatIDFromState(negState, secret, now)
	if !ok || id != -1001234567890 {
		t.Fatalf("negative id: %d ok=%v", id, ok)
	}
}

func split2(s string) []string {
	for i := 0; i < len(s); i++ {
		if s[i] == ':' {
			return []string{s[:i], s[i+1:]}
		}
	}
	return []string{s}
}

func TestStateRejectsTamperedAndExpired(t *testing.T) {
	secret := "test-secret"
	now := time.Unix(1_700_000_000, 0)

	expired := manualState(42, now.Unix()-1, secret)
	if _, ok := getChatIDFromState(expired, secret, now); ok {
		t.Fatal("expired state accepted")
	}
	good := manualState(42, now.Unix()+600, secret)
	// Tamper with the payload first char.
	tampered := "A" + good[1:]
	if _, ok := getChatIDFromState(tampered, secret, now); ok {
		t.Fatal("tampered state accepted")
	}
	// Wrong secret.
	if _, ok := getChatIDFromState(good, "other-secret", now); ok {
		t.Fatal("wrong-secret state accepted")
	}
	if _, ok := getChatIDFromState("", secret, now); ok {
		t.Fatal("empty state accepted")
	}
	if _, ok := getChatIDFromState("no-colon-here", secret, now); ok {
		t.Fatal("malformed state accepted")
	}
	// Boundary: expiry == now is still valid.
	boundary := manualState(42, now.Unix(), secret)
	if id, ok := getChatIDFromState(boundary, secret, now); !ok || id != 42 {
		t.Fatalf("boundary state: id=%d ok=%v", id, ok)
	}
}

func TestCallWithRecovery(t *testing.T) {
	ran := false
	callWithRecovery("test-normal", func() { ran = true })
	if !ran {
		t.Fatal("normal function did not run")
	}
	callWithRecovery("test-panic", func() { panic("boom") }) // must not propagate
}

func TestIsTimeOff(t *testing.T) {
	store := NewHolidayStore()
	// 2026-12-30 is a Wednesday. 10:00 in Almaty = 05:00 UTC.
	work := time.Date(2026, 12, 30, 5, 0, 0, 0, time.UTC)
	if store.IsTimeOff(work) {
		t.Fatal("Wed 10:00 Almaty should be working time")
	}
	saturday := time.Date(2026, 12, 26, 5, 0, 0, 0, time.UTC) // Saturday
	if !store.IsTimeOff(saturday) {
		t.Fatal("Saturday should be time off")
	}
	early := time.Date(2026, 12, 30, 1, 0, 0, 0, time.UTC) // 06:00 Almaty
	if !store.IsTimeOff(early) {
		t.Fatal("before 08:00 should be time off")
	}
	late := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC) // 19:00 Almaty
	if !store.IsTimeOff(late) {
		t.Fatal("19:00 should be time off")
	}
	// Holiday: Thu 2026-12-31 (end exclusive covers 31st only).
	from := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	hs := []Holiday{{From: from, To: to, Title: "NY"}}
	store.ptr.Store(&hs)
	hol := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	if !store.IsTimeOff(hol) {
		t.Fatal("holiday should be time off")
	}
	if store.IsTimeOff(work) {
		t.Fatal("day before holiday should be working time")
	}
}
