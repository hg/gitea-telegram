package main

// Minimal Telegram Bot API client and update dispatcher.
//
// Only the API surface this bot actually uses is implemented (long
// polling, send/edit message, callback answers, bot commands,
// multipart photo/document uploads).
//
// Polling semantics: offset advances past an update only after it
// has been dispatched, so an undispatched tail of a batch is
// redelivered after a restart instead of being lost; handlers run
// on a context detached from shutdown (bounded by
// updateHandlerTimeout) so in-flight work can finish; 401/409 are
// fatal with no offset sync; 429/5xx/network errors retry with
// retry_after or 5s; on stop, a best-effort offset sync
// getUpdates{offset, limit:1}.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type,omitempty"`
}

type Message struct {
	MessageID      int64    `json:"message_id"`
	Chat           Chat     `json:"chat"`
	Text           *string  `json:"text,omitempty"`
	ReplyToMessage *Message `json:"reply_to_message,omitempty"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	Data    *string  `json:"data,omitempty"`
	Message *Message `json:"message,omitempty"`
}

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message,omitempty"`
	EditedMessage *Message       `json:"edited_message,omitempty"`
	CallbackQuery *CallbackQuery `json:"callback_query,omitempty"`
}

type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

type BotInfo struct {
	ID       int64  `json:"id"`
	Username string `json:"username,omitempty"`
}

type LinkPreviewOptions struct {
	IsDisabled *bool `json:"is_disabled,omitempty"`
}

type ReplyParameters struct {
	MessageID                int64 `json:"message_id"`
	AllowSendingWithoutReply *bool `json:"allow_sending_without_reply,omitempty"`
}

type InlineKeyboardButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

type SendMessageExtra struct {
	ParseMode           string                `json:"parse_mode,omitempty"`
	LinkPreviewOptions  *LinkPreviewOptions   `json:"link_preview_options,omitempty"`
	DisableNotification *bool                 `json:"disable_notification,omitempty"`
	ReplyParameters     *ReplyParameters      `json:"reply_parameters,omitempty"`
	ReplyMarkup         *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
}

type EditMessageTextExtra struct {
	ParseMode          string                `json:"parse_mode,omitempty"`
	LinkPreviewOptions *LinkPreviewOptions   `json:"link_preview_options,omitempty"`
	ReplyMarkup        *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
}

type SendMediaExtra struct {
	DisableNotification *bool            `json:"disable_notification,omitempty"`
	ReplyParameters     *ReplyParameters `json:"reply_parameters,omitempty"`
}

type ResponseParameters struct {
	RetryAfter *int64 `json:"retry_after,omitempty"`
}

type UploadFile struct {
	Buffer      []byte
	Filename    string
	ContentType string
}

func callbackButton(text, data string) InlineKeyboardButton {
	return InlineKeyboardButton{Text: text, CallbackData: data}
}

func inlineKeyboard(rows [][]InlineKeyboardButton) *InlineKeyboardMarkup {
	return &InlineKeyboardMarkup{InlineKeyboard: rows}
}

type TelegramError struct {
	Code        int
	Description string
	Parameters  *ResponseParameters
}

func (e *TelegramError) Error() string {
	return fmt.Sprintf("%d: %s", e.Code, e.Description)
}

type apiResponse struct {
	Ok          bool                `json:"ok"`
	Result      json.RawMessage     `json:"result"`
	ErrorCode   *int                `json:"error_code"`
	Description string              `json:"description"`
	Parameters  *ResponseParameters `json:"parameters"`
}

// Context passed to handlers.
type Context struct {
	Ctx           context.Context
	Update        Update
	Chat          *Chat
	Message       *Message
	CallbackQuery *CallbackQuery
	Match         []string
	Bot           *TelegramBot

	bot *TelegramBot
}

func (c *Context) requireChat() (*Chat, error) {
	if c.Chat == nil {
		return nil, fmt.Errorf("context has no chat")
	}
	return c.Chat, nil
}

func (c *Context) Reply(text string, extra *SendMessageExtra) (*Message, error) {
	chat, err := c.requireChat()
	if err != nil {
		return nil, err
	}
	return c.Bot.SendMessage(c.Ctx, chat.ID, text, extra)
}

func (c *Context) ReplyWithMarkdown(text string) (*Message, error) {
	chat, err := c.requireChat()
	if err != nil {
		return nil, err
	}
	return c.Bot.SendMessage(c.Ctx, chat.ID, text, &SendMessageExtra{ParseMode: "Markdown"})
}

func (c *Context) EditMessageText(text string, extra *EditMessageTextExtra) (*Message, error) {
	if c.CallbackQuery == nil || c.CallbackQuery.Message == nil {
		return nil, fmt.Errorf("context has no callback message to edit")
	}
	m := c.CallbackQuery.Message
	return c.Bot.EditMessageText(c.Ctx, m.Chat.ID, m.MessageID, text, extra)
}

func (c *Context) AnswerCbQuery(text ...string) error {
	if c.CallbackQuery == nil {
		return fmt.Errorf("context has no callback query to answer")
	}
	var t *string
	if len(text) > 0 {
		t = &text[0]
	}
	return c.Bot.AnswerCallbackQuery(c.Ctx, c.CallbackQuery.ID, t)
}

type MessageHandler func(*Context) error
type TextHandler func(*Context) error
type EditedMessageHandler func(*Context) error
type ActionHandler func(*Context) error
type ErrorHandler func(*Context, error)

type actionRegistration struct {
	pattern *regexp.Regexp
	handler ActionHandler
}

var reCommand = regexp.MustCompile(`^/([a-zA-Z0-9_]+)(?:@([a-zA-Z0-9_]+))?(?:\s|$)`)

type TelegramBot struct {
	BotInfo *BotInfo

	token      string
	httpClient *http.Client
	apiRoot    string

	commands       map[string]MessageHandler
	actions        []actionRegistration
	textHandlers   []TextHandler
	editedHandlers []EditedMessageHandler
	errorHandler   ErrorHandler
	offset         int64

	// Per-call deadlines (tests may shrink them).
	apiTimeout        time.Duration
	getUpdatesTimeout time.Duration
}

// NewTelegramBot creates a bot. httpClient nil means http.DefaultClient;
// apiRoot "" means https://api.telegram.org.
func NewTelegramBot(token string, httpClient *http.Client, apiRoot string) *TelegramBot {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if apiRoot == "" {
		apiRoot = "https://api.telegram.org"
	}
	return &TelegramBot{
		token:             token,
		httpClient:        httpClient,
		apiRoot:           strings.TrimRight(apiRoot, "/"),
		commands:          make(map[string]MessageHandler),
		apiTimeout:        30 * time.Second,
		getUpdatesTimeout: 65 * time.Second,
	}
}

func (b *TelegramBot) Command(name string, handler MessageHandler) *TelegramBot {
	b.commands[strings.ToLower(name)] = handler
	return b
}

func (b *TelegramBot) Help(handler MessageHandler) *TelegramBot {
	return b.Command("help", handler)
}

func (b *TelegramBot) Start(handler MessageHandler) *TelegramBot {
	return b.Command("start", handler)
}

func (b *TelegramBot) Action(pattern string, handler ActionHandler) *TelegramBot {
	b.actions = append(b.actions, actionRegistration{pattern: regexp.MustCompile(pattern), handler: handler})
	return b
}

func (b *TelegramBot) OnText(handler TextHandler) *TelegramBot {
	b.textHandlers = append(b.textHandlers, handler)
	return b
}

func (b *TelegramBot) OnEditedMessage(handler EditedMessageHandler) *TelegramBot {
	b.editedHandlers = append(b.editedHandlers, handler)
	return b
}

func (b *TelegramBot) OnError(handler ErrorHandler) *TelegramBot {
	b.errorHandler = handler
	return b
}

func (b *TelegramBot) apiURL(method string) string {
	return b.apiRoot + "/bot" + b.token + "/" + method
}

func (b *TelegramBot) parseResult(method string, status int, body []byte, out any) error {
	var resp apiResponse
	decErr := json.Unmarshal(body, &resp)
	if decErr == nil && resp.Ok {
		if out != nil && len(resp.Result) > 0 && string(resp.Result) != "null" {
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return err
			}
		}
		return nil
	}
	if decErr == nil && resp.ErrorCode != nil {
		return &TelegramError{Code: *resp.ErrorCode, Description: resp.Description, Parameters: resp.Parameters}
	}
	return fmt.Errorf("telegram %s failed: %d", method, status)
}

func (b *TelegramBot) callAPI(ctx context.Context, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Per-method deadline: long-poll getUpdates must outlast its
	// 50s server-side timeout; everything else gets 30s. A firing
	// deadline is a retryable stall, not shutdown (see poll).
	timeout := b.apiTimeout
	if method == "getUpdates" {
		timeout = b.getUpdatesTimeout
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var payload []byte
	var err error
	if params == nil {
		payload = []byte("{}")
	} else {
		payload, err = json.Marshal(params)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.apiURL(method), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return b.parseResult(method, resp.StatusCode, body, out)
}

type formField struct {
	key   string
	value string
}

func (b *TelegramBot) callMultipart(ctx context.Context, method string, fields []formField, files []uploadPart, out any) error {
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
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return b.parseResult(method, resp.StatusCode, body, out)
}

func (b *TelegramBot) GetMe(ctx context.Context) (*BotInfo, error) {
	var info BotInfo
	if err := b.callAPI(ctx, "getMe", map[string]any{}, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (b *TelegramBot) DeleteWebhook(ctx context.Context) error {
	var ok bool
	return b.callAPI(ctx, "deleteWebhook", map[string]bool{}, &ok)
}

func (b *TelegramBot) GetUpdates(ctx context.Context, params map[string]any) ([]Update, error) {
	var updates []Update
	if err := b.callAPI(ctx, "getUpdates", params, &updates); err != nil {
		return nil, err
	}
	if updates == nil {
		updates = []Update{}
	}
	return updates, nil
}

func (b *TelegramBot) SetMyCommands(ctx context.Context, commands []BotCommand) error {
	var ok bool
	return b.callAPI(ctx, "setMyCommands", map[string]any{"commands": commands}, &ok)
}

func (b *TelegramBot) GetMyCommands(ctx context.Context) ([]BotCommand, error) {
	var commands []BotCommand
	if err := b.callAPI(ctx, "getMyCommands", map[string]bool{}, &commands); err != nil {
		return nil, err
	}
	return commands, nil
}

type sendMessageParams struct {
	ChatID              int64                 `json:"chat_id"`
	Text                string                `json:"text"`
	ParseMode           string                `json:"parse_mode,omitempty"`
	LinkPreviewOptions  *LinkPreviewOptions   `json:"link_preview_options,omitempty"`
	DisableNotification *bool                 `json:"disable_notification,omitempty"`
	ReplyParameters     *ReplyParameters      `json:"reply_parameters,omitempty"`
	ReplyMarkup         *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
}

func (b *TelegramBot) SendMessage(ctx context.Context, chatID int64, text string, extra *SendMessageExtra) (*Message, error) {
	p := sendMessageParams{ChatID: chatID, Text: text}
	if extra != nil {
		p.ParseMode = extra.ParseMode
		p.LinkPreviewOptions = extra.LinkPreviewOptions
		p.DisableNotification = extra.DisableNotification
		p.ReplyParameters = extra.ReplyParameters
		p.ReplyMarkup = extra.ReplyMarkup
	}
	var msg Message
	if err := b.callAPI(ctx, "sendMessage", p, &msg); err != nil {
		return nil, err
	}
	return &msg, nil
}

type editMessageParams struct {
	ChatID             int64                 `json:"chat_id"`
	MessageID          int64                 `json:"message_id"`
	Text               string                `json:"text"`
	ParseMode          string                `json:"parse_mode,omitempty"`
	LinkPreviewOptions *LinkPreviewOptions   `json:"link_preview_options,omitempty"`
	ReplyMarkup        *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
}

func (b *TelegramBot) EditMessageText(ctx context.Context, chatID, messageID int64, text string, extra *EditMessageTextExtra) (*Message, error) {
	p := editMessageParams{ChatID: chatID, MessageID: messageID, Text: text}
	if extra != nil {
		p.ParseMode = extra.ParseMode
		p.LinkPreviewOptions = extra.LinkPreviewOptions
		p.ReplyMarkup = extra.ReplyMarkup
	}
	var msg Message
	if err := b.callAPI(ctx, "editMessageText", p, &msg); err != nil {
		return nil, err
	}
	return &msg, nil
}

func (b *TelegramBot) AnswerCallbackQuery(ctx context.Context, id string, text *string) error {
	params := struct {
		CallbackQueryID string  `json:"callback_query_id"`
		Text            *string `json:"text,omitempty"`
	}{CallbackQueryID: id, Text: text}
	var ok bool
	return b.callAPI(ctx, "answerCallbackQuery", params, &ok)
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

func (b *TelegramBot) SendPhoto(ctx context.Context, chatID int64, file UploadFile, extra *SendMediaExtra) (*Message, error) {
	var msg Message
	err := b.callMultipart(ctx, "sendPhoto", mediaFields(chatID, extra), []uploadPart{{"photo", file}}, &msg)
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

func (b *TelegramBot) SendDocument(ctx context.Context, chatID int64, file UploadFile, extra *SendMediaExtra) (*Message, error) {
	var msg Message
	err := b.callMultipart(ctx, "sendDocument", mediaFields(chatID, extra), []uploadPart{{"document", file}}, &msg)
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

func (b *TelegramBot) SendMediaGroup(ctx context.Context, chatID int64, files []UploadFile, extra *SendMediaExtra) ([]Message, error) {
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

func (b *TelegramBot) createContext(ctx context.Context, update Update) *Context {
	var chat *Chat
	if update.Message != nil {
		chat = &update.Message.Chat
	} else if update.EditedMessage != nil {
		chat = &update.EditedMessage.Chat
	} else if update.CallbackQuery != nil && update.CallbackQuery.Message != nil {
		chat = &update.CallbackQuery.Message.Chat
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return &Context{
		Ctx:           ctx,
		Update:        update,
		Chat:          chat,
		Message:       update.Message,
		CallbackQuery: update.CallbackQuery,
		Bot:           b,
		bot:           b,
	}
}

func (b *TelegramBot) dispatch(c *Context) error {
	update := c.Update

	if update.CallbackQuery != nil {
		data := derefStr(update.CallbackQuery.Data)
		for _, act := range b.actions {
			if match := act.pattern.FindStringSubmatch(data); match != nil {
				c.Match = match
				return act.handler(c)
			}
		}
		return nil
	}

	if update.EditedMessage != nil {
		for _, handler := range b.editedHandlers {
			if err := handler(c); err != nil {
				return err
			}
		}
		return nil
	}

	if update.Message != nil {
		text := update.Message.Text
		if text != nil && strings.HasPrefix(*text, "/") {
			match := reCommand.FindStringSubmatch(*text)
			usernameOk := false
			if match != nil {
				usernameOk = match[2] == "" || b.BotInfo == nil || b.BotInfo.Username == "" ||
					strings.EqualFold(match[2], b.BotInfo.Username)
			}
			if match != nil && usernameOk {
				if handler, ok := b.commands[strings.ToLower(match[1])]; ok {
					return handler(c)
				}
			}
		}
		if text != nil {
			for _, handler := range b.textHandlers {
				if err := handler(c); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *TelegramBot) HandleUpdate(ctx context.Context, update Update) {
	c := b.createContext(ctx, update)
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("panic recovered in update handler", "panic", r, "stack", string(debug.Stack()))
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		return b.dispatch(c)
	}()
	if err != nil {
		if b.errorHandler != nil {
			b.errorHandler(c, err)
		} else {
			slog.Error("response handler failed", "error", err)
		}
	}
}

// updateHandlerTimeout bounds a handler detached from the poll
// context during shutdown. Legitimate handlers are far quicker
// (every API call inside them already has a <=30s timeout and the
// longest handler sleep loop is 5s), so this only guards against a
// handler wedged outside those calls.
const updateHandlerTimeout = time.Minute

func (b *TelegramBot) poll(ctx context.Context) error {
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
			var terr *TelegramError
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
			if err := sleepCtx(ctx, time.Duration(retryAfterSec)*time.Second); err != nil {
				return nil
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
func (b *TelegramBot) Launch(ctx context.Context) error {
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
