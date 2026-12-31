package bot

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/notification"
	"github.com/hg/gitea-telegram/internal/store"
	"github.com/hg/gitea-telegram/internal/telegram"
	"github.com/hg/gitea-telegram/internal/telegramhtml"
)

func notificationExtra(m *localization.Catalog, nt *store.Notification, silent bool) *telegram.SendMessageExtra {
	return &telegram.SendMessageExtra{
		ParseMode:           "HTML",
		LinkPreviewOptions:  &telegram.LinkPreviewOptions{IsDisabled: boolPtr(true)},
		DisableNotification: boolPtr(silent),
		ReplyMarkup: inlineKeyboard([][]telegram.InlineKeyboardButton{
			{
				issueButton(m.BeginIssue, actionStartIssue, nt.ReceiverID, nt.IssueID),
				issueButton(m.UnsubIssue, actionUnsubIssue, nt.ReceiverID, nt.IssueID),
			},
		}),
	}
}

func (a *Bot) sendNotification(ctx context.Context, nt *store.Notification, silent bool) {
	type delivery struct {
		text  string
		extra *telegram.SendMessageExtra
	}
	translations := make(map[*localization.Catalog]delivery)
	var attachments []notification.DownloadedAttachment
	profileMessages := localization.ForProfile(nt.ReceiverLanguage, nil)

	// Most users have only one subscribed chat, so resending logic
	// stays simple: if delivery succeeded to at least one chat, the
	// notification counts as delivered.
	sent := false

	for _, chatID := range nt.ChatIDs {
		messages := profileMessages
		if messages == nil {
			messages = a.ChatMessages(chatID)
		}
		prepared, ok := translations[messages]
		if !ok {
			message := notification.Format(messages, nt, a.cfg.GiteaURL)
			// The same files are attached regardless of language.
			if len(translations) == 0 {
				attachments = notification.DownloadAttachments(ctx, a.gitea, message.Attachments)
			}
			prepared = delivery{
				text:  telegramhtml.Truncate(message.Text, 4096, messages.TruncationMarker),
				extra: notificationExtra(messages, nt, silent),
			}
			translations[messages] = prepared
		}
		if a.deliverToChat(ctx, nt.ID, chatID, prepared.text, prepared.extra, attachments) {
			sent = true
		}
	}

	if sent {
		if _, err := a.store.MarkNotificationRead(ctx, nt.ID); err != nil {
			slog.Error("could not mark notification as read", "notification_id", nt.ID, "error", err)
		}
	}
}

func (a *Bot) deliverToChat(ctx context.Context, notificationID, chatID int64, text string, extra *telegram.SendMessageExtra, attachments []notification.DownloadedAttachment) (sent bool) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("could not send message", "chat_id", chatID, "panic", r)
		}
	}()

	msg, err := a.bot.SendMessage(ctx, chatID, text, extra)
	if err != nil {
		a.handleDeliveryError(ctx, chatID, err)
		return false
	}

	// Text delivery counts even if recording the reply target or sending media fails.
	sent = true
	if _, err := a.store.SaveMessage(ctx, msg.MessageID, chatID, notificationID); err != nil {
		slog.Error("could not save message", "chat_id", chatID, "error", err)
	}
	if len(attachments) > 0 {
		if err := notification.SendAttachments(ctx, a.bot, chatID, msg.MessageID, attachments, *extra.DisableNotification); err != nil {
			a.handleDeliveryError(ctx, chatID, err)
		}
	}
	return sent
}

func (a *Bot) handleDeliveryError(ctx context.Context, chatID int64, err error) {
	slog.Error("could not send message", "chat_id", chatID, "error", err)
	var telegramErr *telegram.Error
	if errors.As(err, &telegramErr) && telegramErr.Code == http.StatusForbidden {
		if _, err := a.store.UnsubscribeUserByChat(ctx, chatID); err != nil {
			slog.Error("could not unsubscribe user by chat", "chat_id", chatID, "error", err)
		}
	}
}

func (a *Bot) processNotifications(ctx context.Context) {
	if ctx.Err() != nil {
		slog.Info("application stopped, not processing notifications")
		return
	}
	silent := a.timeOff.IsTimeOff(time.Now())
	notifications, err := a.store.GetNotifications(ctx, silent)
	if err != nil {
		slog.Error("could not send notifications", "error", err)
		return
	}
	for i := range notifications {
		if ctx.Err() != nil {
			return
		}
		callWithRecovery("sendNotification", func() {
			a.sendNotification(ctx, &notifications[i], silent)
		})
	}
}

// PollNotifications waits one period before each run: the interval is
// between completions and there are no catch-up bursts.
func (a *Bot) PollNotifications(ctx context.Context) {
	for {
		if err := sleepCtx(ctx, a.cfg.NotificationCheckPeriod); err != nil {
			return
		}
		a.processNotifications(ctx)
	}
}
