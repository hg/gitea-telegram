package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Error struct {
	Code        int
	Description string
	Parameters  *ResponseParameters
}

func (e *Error) Error() string {
	return fmt.Sprintf("%d: %s", e.Code, e.Description)
}

type apiResponse struct {
	Ok          bool                `json:"ok"`
	Result      json.RawMessage     `json:"result"`
	ErrorCode   *int                `json:"error_code"`
	Description string              `json:"description"`
	Parameters  *ResponseParameters `json:"parameters"`
}

type Bot struct {
	BotInfo *BotInfo

	token      string
	httpClient *http.Client
	apiRoot    string

	commands       map[string]MessageHandler
	actions        []actionRegistration
	textHandlers   []TextHandler
	editedHandlers []EditedMessageHandler
	beforeDispatch func(*Context)
	errorHandler   ErrorHandler
	offset         int64
}

// NewBot creates a bot. httpClient nil means http.DefaultClient;
// apiRoot "" means https://api.telegram.org.
func NewBot(token string, httpClient *http.Client, apiRoot string) *Bot {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if apiRoot == "" {
		apiRoot = "https://api.telegram.org"
	}
	return &Bot{
		token:      token,
		httpClient: httpClient,
		apiRoot:    strings.TrimRight(apiRoot, "/"),
		commands:   make(map[string]MessageHandler),
	}
}

func (b *Bot) apiURL(method string) string {
	return b.apiRoot + "/bot" + b.token + "/" + method
}

func (b *Bot) parseResult(method string, status int, body []byte, out any) error {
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
		return &Error{Code: *resp.ErrorCode, Description: resp.Description, Parameters: resp.Parameters}
	}
	return fmt.Errorf("telegram %s failed: %d", method, status)
}

func (b *Bot) callAPI(ctx context.Context, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Per-method deadline: long-poll getUpdates must outlast its
	// 50s server-side timeout; everything else gets 30s. A firing
	// deadline is a retryable stall, not shutdown (see poll).
	timeout := 30 * time.Second
	if method == "getUpdates" {
		timeout = 65 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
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
	return b.do(req, method, out)
}

func (b *Bot) do(req *http.Request, method string, out any) error {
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

func (b *Bot) GetMe(ctx context.Context) (*BotInfo, error) {
	var info BotInfo
	if err := b.callAPI(ctx, "getMe", map[string]any{}, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (b *Bot) DeleteWebhook(ctx context.Context) error {
	var ok bool
	return b.callAPI(ctx, "deleteWebhook", map[string]bool{}, &ok)
}

func (b *Bot) GetUpdates(ctx context.Context, params map[string]any) ([]Update, error) {
	var updates []Update
	if err := b.callAPI(ctx, "getUpdates", params, &updates); err != nil {
		return nil, err
	}
	if updates == nil {
		updates = []Update{}
	}
	return updates, nil
}

func (b *Bot) SetMyCommands(ctx context.Context, commands []BotCommand, language string) error {
	params := struct {
		Commands []BotCommand `json:"commands"`
		Language string       `json:"language_code,omitempty"`
	}{Commands: commands, Language: language}
	var ok bool
	return b.callAPI(ctx, "setMyCommands", params, &ok)
}

func (b *Bot) GetMyCommands(ctx context.Context, language string) ([]BotCommand, error) {
	params := struct {
		Language string `json:"language_code,omitempty"`
	}{Language: language}
	var commands []BotCommand
	if err := b.callAPI(ctx, "getMyCommands", params, &commands); err != nil {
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

func (b *Bot) SendMessage(ctx context.Context, chatID int64, text string, extra *SendMessageExtra) (*Message, error) {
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

func (b *Bot) EditMessageText(ctx context.Context, chatID, messageID int64, text string, extra *EditMessageTextExtra) (*Message, error) {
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

func (b *Bot) AnswerCallbackQuery(ctx context.Context, id string, text *string) error {
	params := struct {
		CallbackQueryID string  `json:"callback_query_id"`
		Text            *string `json:"text,omitempty"`
	}{CallbackQueryID: id, Text: text}
	var ok bool
	return b.callAPI(ctx, "answerCallbackQuery", params, &ok)
}
