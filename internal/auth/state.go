package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"strings"
	"time"
)

// The OAuth state format is fixed — base64(JSON{"id":chatId,
// "ts":expiryUnix}) + ":" + base64(HMAC-SHA256(secret, base64json)),
// 600s TTL — so a state issued by one build validates in another
// during dual-running.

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
