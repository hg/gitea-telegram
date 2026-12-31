package telegram

import (
	"context"
	"errors"
	"time"
)

// updateHandlerTimeout bounds a handler detached from the poll
// context during shutdown. Legitimate handlers are far quicker
// (every API call inside them already has a <=30s timeout and the
// longest handler sleep loop is 5s), so this only guards against a
// handler wedged outside those calls.
const updateHandlerTimeout = time.Minute

func (b *Bot) poll(ctx context.Context) error {
	skipOffsetSync := false
	defer func() {
		if !skipOffsetSync {
			syncCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = b.GetUpdates(syncCtx, map[string]any{"offset": b.offset, "limit": 1})
		}
	}()

	for {
		if ctx.Err() != nil {
			return nil
		}
		updates, err := b.GetUpdates(ctx, map[string]any{
			"offset":          b.offset,
			"timeout":         50,
			"allowed_updates": []string{"message", "edited_message", "callback_query"},
		})
		if err != nil {
			// Only parent-context cancellation is shutdown. Errors
			// from the per-call deadline in callAPI (a stalled
			// long-poll) leave ctx alive and fall through to the
			// retryable path below.
			if ctx.Err() != nil {
				return nil
			}
			var terr *Error
			if errors.As(err, &terr) && (terr.Code == 401 || terr.Code == 409) {
				skipOffsetSync = true
				return err
			}
			retryable := true
			if terr != nil {
				retryable = terr.Code == 429 || terr.Code >= 500
			}
			if !retryable {
				return err
			}
			retryAfterSec := int64(5)
			if terr != nil && terr.Parameters != nil && terr.Parameters.RetryAfter != nil {
				retryAfterSec = *terr.Parameters.RetryAfter
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Duration(retryAfterSec) * time.Second):
			}
			continue
		}
		for _, update := range updates {
			if ctx.Err() != nil {
				// Leave b.offset at this update: neither it nor
				// the rest of the batch was dispatched, and the
				// offset sync on return must not confirm them.
				// They are redelivered on the next launch.
				break
			}
			hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), updateHandlerTimeout)
			b.HandleUpdate(hctx, update)
			cancel()
			b.offset = update.UpdateID + 1
		}
	}
}

// Launch fetches bot info, deletes any webhook and long-polls until
// ctx is cancelled or a fatal Telegram error occurs.
func (b *Bot) Launch(ctx context.Context) error {
	info, err := b.GetMe(ctx)
	if err != nil {
		return err
	}
	b.BotInfo = info
	if err := b.DeleteWebhook(ctx); err != nil {
		return err
	}
	return b.poll(ctx)
}
