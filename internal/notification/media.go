package notification

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/hg/gitea-telegram/internal/gitea"
	"github.com/hg/gitea-telegram/internal/telegram"
)

type DownloadedAttachment struct {
	AttachmentRef
	Buffer      []byte
	ContentType string
}

func DownloadAttachments(ctx context.Context, gitea *gitea.Client, refs []AttachmentRef) []DownloadedAttachment {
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
				slog.Error("promise failed", "what", "download attachment", "error", err)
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

func SendAttachments(ctx context.Context, bot *telegram.Bot, chatID, origMsgID int64, attachments []DownloadedAttachment, silent bool) error {
	extra := &telegram.SendMediaExtra{
		DisableNotification: &silent,
		ReplyParameters:     &telegram.ReplyParameters{MessageID: origMsgID, AllowSendingWithoutReply: new(true)},
	}

	isPhoto := func(a DownloadedAttachment) bool {
		contentType := a.ContentType
		if idx := strings.Index(contentType, ";"); idx >= 0 {
			contentType = strings.TrimSpace(contentType[:idx])
		}
		contentType = strings.ToLower(contentType)
		return a.Image || (strings.HasPrefix(contentType, "image/") && contentType != "image/svg+xml")
	}
	toUpload := func(a DownloadedAttachment) telegram.UploadFile {
		return telegram.UploadFile{Buffer: a.Buffer, Filename: a.Filename, ContentType: a.ContentType}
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
		files := make([]telegram.UploadFile, len(photos))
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
