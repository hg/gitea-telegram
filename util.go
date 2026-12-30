package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"runtime/debug"
	"time"
)

// sleepCtx sleeps for d or until ctx is done.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// randomID returns hex-encoded random bytes, len chars.
func randomID(length int) string {
	if length <= 0 {
		return ""
	}
	buf := make([]byte, (length+1)/2)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failure is effectively fatal; fall back to zeros
		// is wrong, so panic like a broken entropy source deserves.
		panic(err)
	}
	s := hex.EncodeToString(buf)
	if len(s) > length {
		s = s[:length]
	}
	return s
}

func boolPtr(b bool) *bool { return &b }

func strPtr(s string) *string { return &s }

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// callWithRecovery runs fn, converting a panic into a logged
// error so one poison update/notification cannot kill the process.
func callWithRecovery(what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic recovered", "where", what, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	fn()
}

// suppressErr logs a failed operation.
func suppressErr(what string, err error) {
	if err != nil {
		slog.Error("promise failed", "what", what, "error", err)
	}
}
