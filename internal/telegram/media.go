package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"time"
)

type formField struct {
	key   string
	value string
}

func (b *Bot) callMultipart(ctx context.Context, method string, fields []formField, files []uploadPart, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range fields {
		if err := w.WriteField(f.key, f.value); err != nil {
			return err
		}
	}
	for _, nf := range files {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, nf.name, nf.file.Filename))
		if nf.file.ContentType != "" {
			header.Set("Content-Type", nf.file.ContentType)
		}
		part, err := w.CreatePart(header)
		if err != nil {
			return err
		}
		if _, err := part.Write(nf.file.Buffer); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.apiURL(method), &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	return b.do(req, method, out)
}

func mediaFields(chatID int64, extra *SendMediaExtra) []formField {
	fields := []formField{{key: "chat_id", value: strconv.FormatInt(chatID, 10)}}
	if extra != nil {
		if extra.DisableNotification != nil {
			fields = append(fields, formField{key: "disable_notification", value: strconv.FormatBool(*extra.DisableNotification)})
		}
		if extra.ReplyParameters != nil {
			raw, _ := json.Marshal(extra.ReplyParameters)
			fields = append(fields, formField{key: "reply_parameters", value: string(raw)})
		}
	}
	return fields
}

type uploadPart struct {
	name string
	file UploadFile
}

func (b *Bot) SendPhoto(ctx context.Context, chatID int64, file UploadFile, extra *SendMediaExtra) (*Message, error) {
	var msg Message
	err := b.callMultipart(ctx, "sendPhoto", mediaFields(chatID, extra), []uploadPart{{"photo", file}}, &msg)
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

func (b *Bot) SendDocument(ctx context.Context, chatID int64, file UploadFile, extra *SendMediaExtra) (*Message, error) {
	var msg Message
	err := b.callMultipart(ctx, "sendDocument", mediaFields(chatID, extra), []uploadPart{{"document", file}}, &msg)
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

func (b *Bot) SendMediaGroup(ctx context.Context, chatID int64, files []UploadFile, extra *SendMediaExtra) ([]Message, error) {
	mediaItems := make([]map[string]string, len(files))
	parts := make([]uploadPart, len(files))
	for i, f := range files {
		mediaItems[i] = map[string]string{"type": "photo", "media": fmt.Sprintf("attach://file%d", i)}
		parts[i] = uploadPart{name: fmt.Sprintf("file%d", i), file: f}
	}
	mediaJSON, _ := json.Marshal(mediaItems)
	fields := append(mediaFields(chatID, extra), formField{key: "media", value: string(mediaJSON)})
	var msgs []Message
	if err := b.callMultipart(ctx, "sendMediaGroup", fields, parts, &msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}
