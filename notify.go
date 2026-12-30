package main

// Notification poll loop, message formatting and attachment handling
// (the Markdown renderer lives in markdown.go).
//
// Over-long rendered messages are truncated to a single <=4096
// UTF-16-unit message (marked) instead of failing every poll until
// the 1-week query window expires.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	reAttachment     = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)\s]+)\)`)
	reAttachmentUUID = regexp.MustCompile(`attachments\/([0-9a-fA-F-]{36})`)
	reImageExtension = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|bmp)$`)
)

type AttachmentRef struct {
	URL      string
	Filename string
	Image    bool
}

type DownloadedAttachment struct {
	AttachmentRef
	Buffer      []byte
	ContentType string
}

type formattedMessage struct {
	Text        string
	Attachments []AttachmentRef
}

func formatType(nt *Notification) string {
	var ct int32 = -1
	if nt.CommentType != nil {
		ct = *nt.CommentType
	}
	switch ct {
	case CommentTypeComment:
		return "Комментарий"
	case CommentTypeReopen:
		if nt.IsPull {
			return "PR переоткрыт"
		}
		return "Задача переоткрыта"
	case CommentTypeClose:
		if nt.IsPull {
			return "Закрыт PR"
		}
		return "Закрыта задача"
	case CommentTypeAssignees:
		return "Назначен ответственный"
	case CommentTypeReviewRequest:
		return "Запрос review"
	case CommentTypeDismissReview:
		return "Ваш review отклонён"
	case CommentTypeReview:
		return "Опубликован review"
	case CommentTypeCode:
		return "Комментарий к коду"
	case CommentTypeMergePull:
		return "PR слит"
	default:
		if nt.IssueClosed {
			if nt.IsPull {
				return "PR закрыт"
			}
			return "Задача закрыта"
		}
		if nt.IsPull {
			return "Новый PR"
		}
		return "Новая задача"
	}
}

func formatHeader(nt *Notification, giteaURL string) (repoURL, header string) {
	repoURL = giteaURL + nt.RepoName
	issueURL := repoURL + "/issues/" + fmt.Sprint(nt.IssueIndex)
	authorURL := giteaURL + derefStr(nt.AuthorName)

	repo := `<a href="` + escapeAttr(repoURL) + `">` + escapeHtml(nt.RepoName) + `</a>`
	authorPart := ""
	if nt.AuthorName != nil && *nt.AuthorName != "" {
		authorPart = ` от <a href="` + escapeAttr(authorURL) + `">` + escapeHtml(*nt.AuthorName) + `</a>`
	}
	issue := `<a href="` + escapeAttr(issueURL) + `">#` + fmt.Sprint(nt.IssueIndex) + ` «` + escapeHtml(nt.IssueName) + `»</a>`

	header = fmt.Sprintf("в %s%s\n<b>%s:</b> %s", repo, authorPart, escapeHtml(formatType(nt)), issue)
	return repoURL, header
}

func formatMessage(nt *Notification, giteaURL string) formattedMessage {
	repoURL, header := formatHeader(nt, giteaURL)

	if nt.CommentText == nil || *nt.CommentText == "" {
		return formattedMessage{Text: fmt.Sprintf("🔔 %s", header)}
	}

	var attachments []AttachmentRef

	// Extract attachments before converting the rest of the
	// comment: current Gitea writes relative destinations such as
	// `![image.png](attachments/<uuid>)` and
	// `[file.xlsx](attachments/<uuid>)`, older ones absolute
	// `/attachments/<uuid>` paths.
	replaced := replaceAttachments(*nt.CommentText, repoURL, &attachments)

	comment := markdownToTelegramHtml(replaced)
	return formattedMessage{
		Text:        fmt.Sprintf("💭 %s\n\n%s", header, comment),
		Attachments: attachments,
	}
}

func replaceAttachments(text, repoURL string, attachments *[]AttachmentRef) string {
	locs := reAttachment.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		match := text[loc[0]:loc[1]]
		bang := text[loc[2]:loc[3]]
		label := text[loc[4]:loc[5]]
		dest := text[loc[6]:loc[7]]

		uuidLoc := reAttachmentUUID.FindStringSubmatchIndex(dest)
		if uuidLoc == nil {
			b.WriteString(text[last:loc[1]])
			last = loc[1]
			continue
		}
		uuid := dest[uuidLoc[2]:uuidLoc[3]]

		filename := strings.TrimSpace(label)
		if filename == "" {
			filename = "attachment-" + uuid
		}
		image := bang == "!" || reImageExtension.MatchString(filename)
		*attachments = append(*attachments, AttachmentRef{
			URL:      repoURL + "/attachments/" + uuid,
			Filename: filename,
			Image:    image,
		})
		kind := "файл"
		if image {
			kind = "изображение"
		}
		b.WriteString(text[last:loc[0]])
		b.WriteString(fmt.Sprintf("(%s ↓ №%d)", kind, len(*attachments)))
		last = loc[1]
		_ = match
	}
	b.WriteString(text[last:])
	return b.String()
}

func downloadAttachments(ctx context.Context, gitea *GiteaClient, refs []AttachmentRef) []DownloadedAttachment {
	if len(refs) == 0 {
		return nil
	}
	results := make([]*DownloadedAttachment, len(refs))
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Add(1)
		go func(i int, ref AttachmentRef) {
			defer wg.Done()
			buf, contentType, err := gitea.DownloadAttachment(ctx, ref.URL)
			if err != nil {
				suppressErr("download attachment", err)
				return
			}
			results[i] = &DownloadedAttachment{AttachmentRef: ref, Buffer: buf, ContentType: contentType}
		}(i, ref)
	}
	wg.Wait()
	var out []DownloadedAttachment
	for _, r := range results {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out
}

func sendImages(ctx context.Context, bot *TelegramBot, chatID, origMsgID int64, attachments []DownloadedAttachment, silent bool) error {
	extra := &SendMediaExtra{
		DisableNotification: boolPtr(silent),
		ReplyParameters:     &ReplyParameters{MessageID: origMsgID, AllowSendingWithoutReply: boolPtr(true)},
	}

	isPhoto := func(a DownloadedAttachment) bool {
		contentType := a.ContentType
		if idx := strings.Index(contentType, ";"); idx >= 0 {
			contentType = strings.TrimSpace(contentType[:idx])
		}
		contentType = strings.ToLower(contentType)
		return a.Image || (strings.HasPrefix(contentType, "image/") && contentType != "image/svg+xml")
	}
	toUpload := func(a DownloadedAttachment) UploadFile {
		return UploadFile{Buffer: a.Buffer, Filename: a.Filename, ContentType: a.ContentType}
	}

	var photos, documents []DownloadedAttachment
	for _, a := range attachments {
		if isPhoto(a) {
			photos = append(photos, a)
		} else {
			documents = append(documents, a)
		}
	}

	if len(photos) == 1 {
		if _, err := bot.SendPhoto(ctx, chatID, toUpload(photos[0]), extra); err != nil {
			return err
		}
	}
	if len(photos) > 1 {
		files := make([]UploadFile, len(photos))
		for i, p := range photos {
			files[i] = toUpload(p)
		}
		if _, err := bot.SendMediaGroup(ctx, chatID, files, extra); err != nil {
			return err
		}
	}
	for _, doc := range documents {
		if _, err := bot.SendDocument(ctx, chatID, toUpload(doc), extra); err != nil {
			return err
		}
	}
	return nil
}

func notificationExtra(nt *Notification, silent bool) *SendMessageExtra {
	return &SendMessageExtra{
		ParseMode:           "HTML",
		LinkPreviewOptions:  &LinkPreviewOptions{IsDisabled: boolPtr(true)},
		DisableNotification: boolPtr(silent),
		ReplyMarkup: inlineKeyboard([][]InlineKeyboardButton{
			{
				callbackButton(msgBeginIssue, fmt.Sprintf("startIssue %d %d", nt.ReceiverID, nt.IssueID)),
				callbackButton(msgUnsubIssue, fmt.Sprintf("unsubIssue %d %d", nt.ReceiverID, nt.IssueID)),
			},
		}),
	}
}

func (a *App) sendNotification(ctx context.Context, nt *Notification, silent bool) {
	message := formatMessage(nt, a.cfg.GiteaURL)
	attachments := downloadAttachments(ctx, a.gitea, message.Attachments)
	extra := notificationExtra(nt, silent)
	text := truncateTelegramText(message.Text, 4096)

	// Most users have only one subscribed chat, so resending logic
	// stays simple: if delivery succeeded to at least one chat, the
	// notification counts as delivered.
	sent := false

	for _, chatID := range nt.ChatIDs {
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("could not send message", "chat_id", chatID, "panic", r)
				}
			}()
			tgMsg, err := a.bot.SendMessage(ctx, chatID, text, extra)
			if err != nil {
				slog.Error("could not send message", "chat_id", chatID, "error", err)
				var terr *TelegramError
				if errors.As(err, &terr) && terr.Code == 403 {
					if _, err := a.store.UnsubscribeUserByChat(ctx, chatID); err != nil {
						slog.Error("could not unsubscribe user by chat", "chat_id", chatID, "error", err)
					}
				}
				return
			}
			// The message is already delivered, so it counts as sent
			// even if recording it for reply lookups fails below;
			// otherwise a deterministic SaveMessage failure (e.g. an
			// FK violation) would resend this notification every poll.
			sent = true
			if _, err := a.store.SaveMessage(ctx, tgMsg.MessageID, chatID, nt.ID); err != nil {
				slog.Error("could not save message", "chat_id", chatID, "error", err)
			}
			if len(attachments) > 0 {
				// Attachments are best effort: failures are logged
				// (and a 403 still unsubscribes the chat) but do not
				// block marking the notification read.
				if err := sendImages(ctx, a.bot, chatID, tgMsg.MessageID, attachments, silent); err != nil {
					slog.Error("could not send message", "chat_id", chatID, "error", err)
					var terr *TelegramError
					if errors.As(err, &terr) && terr.Code == 403 {
						if _, err := a.store.UnsubscribeUserByChat(ctx, chatID); err != nil {
							slog.Error("could not unsubscribe user by chat", "chat_id", chatID, "error", err)
						}
					}
				}
			}
			// sent was set on SendMessage success above: text
			// delivery is what counts. SendMessage failures return
			// early and leave sent=false for a later retry.
		}()
	}

	if sent {
		if _, err := a.store.MarkNotificationRead(ctx, nt.ID); err != nil {
			slog.Error("could not mark notification as read", "notification_id", nt.ID, "error", err)
		}
	}
}

func (a *App) processNotifications(ctx context.Context) {
	if ctx.Err() != nil {
		slog.Info("application stopped, not processing notifications")
		return
	}
	silent := a.holidays.IsTimeOff(time.Now())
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

// notifyLoop waits one period before each run: the interval is
// between completions and there are no catch-up bursts.
func (a *App) notifyLoop(ctx context.Context) {
	for {
		if err := sleepCtx(ctx, a.cfg.NotificationCheckPeriod); err != nil {
			return
		}
		a.processNotifications(ctx)
	}
}
