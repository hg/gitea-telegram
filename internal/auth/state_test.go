package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Hand-built state in the wire format (interop check):
// base64(JSON) + ":" + base64(HMAC-SHA256(secret, base64json)).
func manualState(chatID, ts int64, secret string) string {
	jsonStr := fmt.Sprintf(`{"id":%d,"ts":%d}`, chatID, ts)
	enc := base64.StdEncoding.EncodeToString([]byte(jsonStr))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(enc))
	return enc + ":" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestStateRoundTripAndInterop(t *testing.T) {
	const fakeChatID = 100000000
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
	payload, _, _ := strings.Cut(state, ":")
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := fmt.Sprintf(`{"id":%d,"ts":%d}`, fakeChatID, now.Unix()+1+600)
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
