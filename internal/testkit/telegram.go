package testkit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hg/gitea-telegram/internal/telegram"
)

type TelegramFile struct {
	Filename    string
	ContentType string
	Data        []byte
}

type TelegramCall struct {
	Method string
	URL    string
	Params map[string]any // JSON body params (float64 numbers)
	Fields map[string]string
	Files  map[string]TelegramFile
}

type TelegramReply struct {
	Result any // result payload when Ok
	Code   int // error_code when !Ok (0 => ok)
	Desc   string
	Retry  *int64
}

type Telegram struct {
	mu        sync.Mutex
	calls     []TelegramCall
	responder func(call TelegramCall) TelegramReply
}

func (f *Telegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "expected POST", http.StatusMethodNotAllowed)
		return
	}
	call := TelegramCall{Method: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], URL: r.URL.Path}
	if err := call.readBody(r); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()

	reply := f.responder(call)
	w.Header().Set("Content-Type", "application/json")
	if reply.Code != 0 {
		m := map[string]any{"ok": false, "error_code": reply.Code, "description": reply.Desc}
		if reply.Retry != nil {
			m["parameters"] = map[string]any{"retry_after": *reply.Retry}
		}
		w.WriteHeader(reply.Code)
		_ = json.NewEncoder(w).Encode(m)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": reply.Result})
}

func (c *TelegramCall) readBody(r *http.Request) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return json.NewDecoder(r.Body).Decode(&c.Params)
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return err
	}
	c.Fields = map[string]string{}
	c.Files = map[string]TelegramFile{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return err
		}
		if part.FileName() != "" {
			c.Files[part.FormName()] = TelegramFile{Filename: part.FileName(), ContentType: part.Header.Get("Content-Type"), Data: data}
		} else {
			c.Fields[part.FormName()] = string(data)
		}
	}
}

func (f *Telegram) Calls() []TelegramCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]TelegramCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func NewTelegramBot(t *testing.T, responder func(call TelegramCall) TelegramReply) (*telegram.Bot, *Telegram) {
	t.Helper()
	fake := NewTelegram(responder)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return telegram.NewBot("TESTTOKEN", srv.Client(), srv.URL), fake
}

// ChatID is an obviously fake Telegram chat id used across tests.
const ChatID int64 = 100000000

var Chat = telegram.Chat{ID: ChatID, Type: "private"}

func TextUpdate(text string, updateID int64) telegram.Update {
	return telegram.Update{UpdateID: updateID, Message: &telegram.Message{MessageID: 10, Chat: Chat, Text: &text}}
}

func MessageResult(id int64) TelegramReply {
	return TelegramReply{Result: map[string]any{"message_id": id, "chat": map[string]any{"id": ChatID, "type": "private"}}}
}

func NewTelegram(responder func(TelegramCall) TelegramReply) *Telegram {
	return &Telegram{responder: responder}
}

func TelegramOK() func(TelegramCall) TelegramReply {
	return func(call TelegramCall) TelegramReply {
		switch call.Method {
		case "sendMessage", "editMessageText":
			return MessageResult(50)
		case "sendPhoto", "sendDocument":
			return MessageResult(51)
		case "sendMediaGroup":
			return TelegramReply{Result: []map[string]any{
				{"message_id": 51, "chat": map[string]any{"id": ChatID, "type": "private"}},
			}}
		case "answerCallbackQuery":
			return TelegramReply{Result: true}
		default:
			return TelegramReply{Code: http.StatusBadRequest, Desc: "unexpected Telegram method: " + call.Method}
		}
	}
}
