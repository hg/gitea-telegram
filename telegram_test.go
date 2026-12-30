package main

// Tests use a fake Telegram Bot API server recording calls
// (JSON params and multipart fields/files) and answering per-method.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedFile struct {
	Filename    string
	ContentType string
	Data        []byte
}

type recordedCall struct {
	Method string
	URL    string
	Params map[string]any // JSON body params (float64 numbers)
	Fields map[string]string
	Files  map[string]recordedFile
}

type apiReply struct {
	Result any // result payload when Ok
	Code   int // error_code when !Ok (0 => ok)
	Desc   string
	Retry  *int64
}

type fakeTelegram struct {
	mu        sync.Mutex
	calls     []recordedCall
	responder func(call recordedCall) apiReply
}

func (f *fakeTelegram) handler(w http.ResponseWriter, r *http.Request) {
	call := recordedCall{Method: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], URL: r.URL.Path}
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		call.Fields = map[string]string{}
		call.Files = map[string]recordedFile{}
		mr := multipart.NewReader(r.Body, mustBoundary(ct))
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			data, _ := io.ReadAll(part)
			if part.FileName() != "" {
				call.Files[part.FormName()] = recordedFile{Filename: part.FileName(), ContentType: part.Header.Get("Content-Type"), Data: data}
			} else {
				call.Fields[part.FormName()] = string(data)
			}
		}
	} else {
		body, _ := io.ReadAll(r.Body)
		if len(body) > 0 {
			_ = json.Unmarshal(body, &call.Params)
		}
		if call.Params == nil {
			call.Params = map[string]any{}
		}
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
		_ = json.NewEncoder(w).Encode(m)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": reply.Result})
}

func mustBoundary(contentType string) string {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		panic(err)
	}
	return params["boundary"]
}

func (f *fakeTelegram) snapshot() []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func makeBot(t *testing.T, responder func(call recordedCall) apiReply) (*TelegramBot, *fakeTelegram) {
	t.Helper()
	fake := &fakeTelegram{responder: responder}
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(srv.Close)
	return NewTelegramBot("TESTTOKEN", srv.Client(), srv.URL), fake
}

// fakeChatID is an obviously fake Telegram chat id used across tests.
const fakeChatID int64 = 100000000

var testChat = Chat{ID: fakeChatID, Type: "private"}

func textUpdate(text string, updateID int64) Update {
	return Update{UpdateID: updateID, Message: &Message{MessageID: 10, Chat: testChat, Text: strPtr(text)}}
}

func msgResult(id int64) apiReply {
	return apiReply{Result: map[string]any{"message_id": id, "chat": map[string]any{"id": fakeChatID, "type": "private"}}}
}

func TestCallAPIGetMe(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		return apiReply{Result: map[string]any{"id": 1, "username": "mybot"}}
	})
	me, err := bot.GetMe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if me.ID != 1 || me.Username != "mybot" {
		t.Fatalf("unexpected me: %+v", me)
	}
	calls := fake.snapshot()
	if len(calls) != 1 {
		t.Fatalf("calls: %d", len(calls))
	}
	if calls[0].URL != "/botTESTTOKEN/getMe" {
		t.Errorf("url = %s", calls[0].URL)
	}
	if len(calls[0].Params) != 0 {
		t.Errorf("params should be empty object, got %v", calls[0].Params)
	}
}

func TestCallAPITelegramError(t *testing.T) {
	bot, _ := makeBot(t, func(call recordedCall) apiReply {
		return apiReply{Code: 403, Desc: "Forbidden: bot was blocked by the user"}
	})
	_, err := bot.SendMessage(context.Background(), 1, "hi", nil)
	var terr *TelegramError
	if !errors.As(err, &terr) {
		t.Fatalf("expected TelegramError, got %v", err)
	}
	if terr.Code != 403 || terr.Description != "Forbidden: bot was blocked by the user" {
		t.Fatalf("unexpected error: %+v", terr)
	}
}

func TestSendMessageParams(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		if call.Method == "answerCallbackQuery" {
			return apiReply{Result: true}
		}
		return msgResult(5)
	})

	_, err := bot.SendMessage(context.Background(), fakeChatID, "hello", &SendMessageExtra{
		ParseMode:           "HTML",
		LinkPreviewOptions:  &LinkPreviewOptions{IsDisabled: boolPtr(true)},
		DisableNotification: boolPtr(true),
		ReplyParameters:     &ReplyParameters{MessageID: 50, AllowSendingWithoutReply: boolPtr(true)},
		ReplyMarkup:         inlineKeyboard([][]InlineKeyboardButton{{callbackButton("Go", "go 1")}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	want := map[string]any{
		"chat_id":              float64(fakeChatID),
		"text":                 "hello",
		"parse_mode":           "HTML",
		"link_preview_options": map[string]any{"is_disabled": true},
		"disable_notification": true,
		"reply_parameters":     map[string]any{"message_id": float64(50), "allow_sending_without_reply": true},
		"reply_markup":         map[string]any{"inline_keyboard": []any{[]any{map[string]any{"text": "Go", "callback_data": "go 1"}}}},
	}
	if !reflect.DeepEqual(calls[0].Params, want) {
		t.Errorf("sendMessage params:\n got: %#v\nwant: %#v", calls[0].Params, want)
	}

	if _, err := bot.EditMessageText(context.Background(), fakeChatID, 50, "edited", &EditMessageTextExtra{ParseMode: "Markdown"}); err != nil {
		t.Fatal(err)
	}
	calls = fake.snapshot()
	wantEdit := map[string]any{"chat_id": float64(fakeChatID), "message_id": float64(50), "text": "edited", "parse_mode": "Markdown"}
	if !reflect.DeepEqual(calls[1].Params, wantEdit) {
		t.Errorf("edit params: got %#v want %#v", calls[1].Params, wantEdit)
	}

	if err := bot.AnswerCallbackQuery(context.Background(), "cb1", nil); err != nil {
		t.Fatal(err)
	}
	calls = fake.snapshot()
	if calls[2].Method != "answerCallbackQuery" || calls[2].Params["callback_query_id"] != "cb1" {
		t.Errorf("answer params: %#v", calls[2].Params)
	}
	if _, present := calls[2].Params["text"]; present {
		t.Errorf("absent text should be omitted, got %v", calls[2].Params["text"])
	}
}

func TestSetGetMyCommands(t *testing.T) {
	commands := []BotCommand{{Command: "/help", Description: "help"}}
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		if call.Method == "getMyCommands" {
			return apiReply{Result: commands}
		}
		return apiReply{Result: true}
	})
	if err := bot.SetMyCommands(context.Background(), commands); err != nil {
		t.Fatal(err)
	}
	got, err := bot.GetMyCommands(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, commands) {
		t.Fatalf("commands: %+v", got)
	}
	calls := fake.snapshot()
	raw, _ := json.Marshal(calls[0].Params["commands"])
	var decoded []BotCommand
	_ = json.Unmarshal(raw, &decoded)
	if !reflect.DeepEqual(decoded, commands) {
		t.Errorf("set params commands: %+v", decoded)
	}
}

func TestKeyboardHelpers(t *testing.T) {
	if got := callbackButton("Yes", "y"); got != (InlineKeyboardButton{Text: "Yes", CallbackData: "y"}) {
		t.Fatalf("button: %+v", got)
	}
	got := inlineKeyboard([][]InlineKeyboardButton{
		{callbackButton("A", "a"), callbackButton("B", "b")},
		{callbackButton("C", "c")},
	})
	want := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{
		{{Text: "A", CallbackData: "a"}, {Text: "B", CallbackData: "b"}},
		{{Text: "C", CallbackData: "c"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("keyboard: %+v", got)
	}
}

func TestDispatchCommandReply(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply { return msgResult(11) })
	var seenChat int64
	bot.Command("subscribe", func(c *Context) error {
		seenChat = c.Chat.ID
		_, err := c.Reply("link", nil)
		return err
	})
	bot.HandleUpdate(context.Background(), textUpdate("/subscribe", 1))
	if seenChat != fakeChatID {
		t.Fatalf("seenChat = %d", seenChat)
	}
	calls := fake.snapshot()
	if calls[0].Method != "sendMessage" {
		t.Fatalf("method = %s", calls[0].Method)
	}
	want := map[string]any{"chat_id": float64(fakeChatID), "text": "link"}
	if !reflect.DeepEqual(calls[0].Params, want) {
		t.Errorf("reply params: %#v", calls[0].Params)
	}
}

func TestDispatchOtherBotFallthrough(t *testing.T) {
	bot, _ := makeBot(t, func(call recordedCall) apiReply { return msgResult(11) })
	bot.BotInfo = &BotInfo{ID: 1, Username: "mybot"}
	var seen []string
	bot.Command("subscribe", func(c *Context) error { seen = append(seen, "command"); return nil })
	bot.OnText(func(c *Context) error { seen = append(seen, "text:"+*c.Message.Text); return nil })

	bot.HandleUpdate(context.Background(), textUpdate("/subscribe@otherbot", 1))
	bot.HandleUpdate(context.Background(), textUpdate("/subscribe@mybot", 2))
	bot.HandleUpdate(context.Background(), textUpdate("/unknowncmd", 3))
	bot.HandleUpdate(context.Background(), textUpdate("plain text", 4))

	want := []string{"text:/subscribe@otherbot", "command", "text:/unknowncmd", "text:plain text"}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("seen = %v want %v", seen, want)
	}
}

func TestDispatchEditedMessage(t *testing.T) {
	bot, _ := makeBot(t, func(call recordedCall) apiReply { return msgResult(11) })
	var seen []string
	bot.OnText(func(c *Context) error { seen = append(seen, "text"); return nil })
	bot.OnEditedMessage(func(c *Context) error {
		seen = append(seen, "edited:"+strconv.FormatInt(c.Update.EditedMessage.MessageID, 10)+":"+derefStr(c.Update.EditedMessage.Text))
		return nil
	})
	bot.HandleUpdate(context.Background(), Update{UpdateID: 7, EditedMessage: &Message{MessageID: 42, Chat: testChat, Text: strPtr("new text")}})
	if !reflect.DeepEqual(seen, []string{"edited:42:new text"}) {
		t.Fatalf("seen = %v", seen)
	}
}

func TestDispatchActionMatch(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		if call.Method == "answerCallbackQuery" {
			return apiReply{Result: true}
		}
		return msgResult(50)
	})
	var seenMatch []string
	bot.Action(`toggle (\d+) (\w+)`, func(c *Context) error {
		seenMatch = append([]string{}, c.Match...)
		if err := c.AnswerCbQuery(); err != nil {
			return err
		}
		_, err := c.EditMessageText("done", nil)
		return err
	})
	bot.HandleUpdate(context.Background(), Update{UpdateID: 8, CallbackQuery: &CallbackQuery{
		ID:      "cb9",
		Data:    strPtr("toggle 249 notify_always"),
		Message: &Message{MessageID: 50, Chat: testChat},
	}})
	wantMatch := []string{"toggle 249 notify_always", "249", "notify_always"}
	if !reflect.DeepEqual(seenMatch, wantMatch) {
		t.Fatalf("match = %v want %v", seenMatch, wantMatch)
	}
	calls := fake.snapshot()
	if len(calls) != 2 {
		t.Fatalf("calls = %d", len(calls))
	}
	if calls[0].Method != "answerCallbackQuery" || calls[0].Params["callback_query_id"] != "cb9" {
		t.Errorf("answer call: %+v", calls[0])
	}
	want := map[string]any{"chat_id": float64(fakeChatID), "message_id": float64(50), "text": "done"}
	if calls[1].Method != "editMessageText" || !reflect.DeepEqual(calls[1].Params, want) {
		t.Errorf("edit call: %+v", calls[1])
	}
}

func TestDispatchUnmatchedCallbackNoop(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply { return apiReply{Result: true} })
	called := false
	bot.Action(`toggle (\d+)`, func(c *Context) error { called = true; return nil })
	bot.HandleUpdate(context.Background(), Update{UpdateID: 9, CallbackQuery: &CallbackQuery{
		ID: "cb1", Data: strPtr("something else"), Message: &Message{MessageID: 50, Chat: testChat},
	}})
	if called {
		t.Fatal("handler should not be called")
	}
	if len(fake.snapshot()) != 0 {
		t.Fatal("no API calls expected")
	}
}

func TestDispatchErrorHandler(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply { return msgResult(11) })
	var errorsSeen []string
	bot.OnError(func(c *Context, err error) {
		errorsSeen = append(errorsSeen, err.Error())
		_, _ = c.Reply("failed", nil)
	})
	bot.Command("boom", func(c *Context) error { return errors.New("kaboom") })
	bot.HandleUpdate(context.Background(), textUpdate("/boom", 1))
	if !reflect.DeepEqual(errorsSeen, []string{"kaboom"}) {
		t.Fatalf("errors = %v", errorsSeen)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Params["text"] != "failed" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestHandleUpdateRecoversPanic(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply { return msgResult(11) })
	var seenErr string
	bot.OnError(func(c *Context, err error) {
		seenErr = err.Error()
		_, _ = c.Reply("failed", nil)
	})
	bot.Command("boom", func(c *Context) error { panic("kaboom") })

	bot.HandleUpdate(context.Background(), textUpdate("/boom", 1)) // must not panic

	if !strings.Contains(seenErr, "kaboom") {
		t.Fatalf("error handler saw %q", seenErr)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Params["text"] != "failed" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestPollingRetryOffsetAndSync(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	pollCalls := 0
	var offsets []any
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		switch call.Method {
		case "getMe":
			return apiReply{Result: map[string]any{"id": 1, "username": "mybot"}}
		case "deleteWebhook":
			return apiReply{Result: true}
		case "sendMessage":
			return msgResult(99)
		case "getUpdates":
			if call.Params["limit"] == float64(1) {
				return apiReply{Result: []any{}}
			}
			mu.Lock()
			pollCalls++
			n := pollCalls
			offsets = append(offsets, call.Params["offset"])
			mu.Unlock()
			switch n {
			case 1:
				zero := int64(0)
				return apiReply{Code: 500, Desc: "Internal Server Error", Retry: &zero}
			case 2:
				return apiReply{Result: []Update{textUpdate("hello", 10)}}
			default:
				cancel()
				return apiReply{Result: []Update{}}
			}
		}
		return apiReply{Result: true}
	})

	var seen []string
	bot.OnText(func(c *Context) error {
		seen = append(seen, *c.Message.Text)
		_, err := c.Reply("got it", nil)
		return err
	})

	if err := bot.Launch(ctx); err != nil {
		t.Fatalf("launch: %v", err)
	}
	if !reflect.DeepEqual(seen, []string{"hello"}) {
		t.Fatalf("seen = %v", seen)
	}
	if !reflect.DeepEqual(offsets, []any{float64(0), float64(0), float64(11)}) {
		t.Fatalf("offsets = %v", offsets)
	}
	calls := fake.snapshot()
	if calls[0].Method != "getMe" || calls[1].Method != "deleteWebhook" {
		t.Fatalf("first calls: %s %s", calls[0].Method, calls[1].Method)
	}
	syncCall := calls[len(calls)-1]
	if syncCall.Method != "getUpdates" || syncCall.Params["offset"] != float64(11) || syncCall.Params["limit"] != float64(1) {
		t.Fatalf("sync call = %+v", syncCall)
	}
}

// A getUpdates call that stalls past the client deadline must be
// retried (parent ctx still alive), not treated as shutdown.
func TestPollingStalledGetUpdatesRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	pollCalls := 0
	bot, _ := makeBot(t, func(call recordedCall) apiReply {
		switch call.Method {
		case "getMe":
			return apiReply{Result: map[string]any{"id": 1, "username": "mybot"}}
		case "deleteWebhook":
			return apiReply{Result: true}
		case "sendMessage":
			return msgResult(99)
		case "getUpdates":
			if call.Params["limit"] == float64(1) {
				return apiReply{Result: []Update{}}
			}
			mu.Lock()
			pollCalls++
			n := pollCalls
			mu.Unlock()
			switch n {
			case 1:
				// Stall well past the shrunk client deadline; the
				// client disconnects, we answer into the void.
				time.Sleep(2 * time.Second)
				return apiReply{Result: []Update{}}
			case 2:
				return apiReply{Result: []Update{textUpdate("hello", 10)}}
			default:
				cancel()
				return apiReply{Result: []Update{}}
			}
		}
		return apiReply{Result: true}
	})
	bot.getUpdatesTimeout = 150 * time.Millisecond

	var seen []string
	bot.OnText(func(c *Context) error {
		seen = append(seen, *c.Message.Text)
		_, err := c.Reply("got it", nil)
		return err
	})

	if err := bot.Launch(ctx); err != nil {
		t.Fatalf("launch: %v", err)
	}
	if !reflect.DeepEqual(seen, []string{"hello"}) {
		t.Fatalf("seen = %v (stalled poll must retry and dispatch)", seen)
	}
}

// Shutdown mid-batch: the in-flight handler finishes (its reply is
// delivered despite cancellation), the undispatched remainder is
// not dispatched, and the offset sync confirms only up to the
// dispatched update so the rest is redelivered on the next launch.
func TestPollingStopMidBatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	polls := 0
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		switch call.Method {
		case "getMe":
			return apiReply{Result: map[string]any{"id": 1, "username": "mybot"}}
		case "deleteWebhook":
			return apiReply{Result: true}
		case "sendMessage":
			return msgResult(99)
		case "getUpdates":
			if call.Params["limit"] == float64(1) {
				return apiReply{Result: []any{}}
			}
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			if n == 1 {
				return apiReply{Result: []Update{textUpdate("first", 10), textUpdate("second", 11)}}
			}
			return apiReply{Result: []Update{}}
		}
		return apiReply{Result: true}
	})

	var seen []string
	bot.OnText(func(c *Context) error {
		seen = append(seen, *c.Message.Text)
		if *c.Message.Text == "first" {
			cancel() // simulate SIGTERM arriving mid-batch
		}
		_, err := c.Reply("got it", nil)
		return err
	})

	if err := bot.Launch(ctx); err != nil {
		t.Fatalf("launch: %v", err)
	}
	if !reflect.DeepEqual(seen, []string{"first"}) {
		t.Fatalf("seen = %v, want only the first update dispatched", seen)
	}

	sends, syncs, nonSyncPolls := 0, 0, 0
	for _, c := range fake.snapshot() {
		if c.Method == "sendMessage" {
			sends++
		}
		if c.Method == "getUpdates" && c.Params["limit"] == float64(1) {
			syncs++
			if c.Params["offset"] != float64(11) {
				t.Fatalf("offset sync = %v, want 11 (first update confirmed, second not)", c.Params["offset"])
			}
		}
		if c.Method == "getUpdates" && c.Params["limit"] == nil {
			nonSyncPolls++
		}
	}
	if sends != 1 {
		t.Fatalf("sendMessage calls = %d, want 1 (in-flight reply delivered despite stop)", sends)
	}
	if syncs != 1 || nonSyncPolls != 1 {
		t.Fatalf("syncs = %d, polls = %d, want 1 and 1", syncs, nonSyncPolls)
	}
}

func TestPolling409FatalNoSync(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		switch call.Method {
		case "getMe":
			return apiReply{Result: map[string]any{"id": 1, "username": "mybot"}}
		case "deleteWebhook":
			return apiReply{Result: true}
		default:
			return apiReply{Code: 409, Desc: "Conflict: terminated by other getUpdates request"}
		}
	})
	err := bot.Launch(context.Background())
	var terr *TelegramError
	if !errors.As(err, &terr) || terr.Code != 409 {
		t.Fatalf("err = %v", err)
	}
	for _, c := range fake.snapshot() {
		if c.Method == "getUpdates" && c.Params["limit"] == float64(1) {
			t.Fatal("offset sync must not run after 409")
		}
	}
	polls := 0
	for _, c := range fake.snapshot() {
		if c.Method == "getUpdates" {
			polls++
		}
	}
	if polls != 1 {
		t.Fatalf("poll calls = %d", polls)
	}
}

func TestSendPhotoMultipart(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply { return msgResult(60) })
	_, err := bot.SendPhoto(context.Background(), fakeChatID,
		UploadFile{Buffer: []byte{1, 2, 3}, Filename: "a.png", ContentType: "image/png"},
		&SendMediaExtra{
			ReplyParameters:     &ReplyParameters{MessageID: 50, AllowSendingWithoutReply: boolPtr(true)},
			DisableNotification: boolPtr(true),
		})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if calls[0].Method != "sendPhoto" {
		t.Fatalf("method = %s", calls[0].Method)
	}
	if calls[0].Fields["chat_id"] != strconv.FormatInt(fakeChatID, 10) || calls[0].Fields["disable_notification"] != "true" {
		t.Errorf("fields = %v", calls[0].Fields)
	}
	var rp map[string]any
	if err := json.Unmarshal([]byte(calls[0].Fields["reply_parameters"]), &rp); err != nil {
		t.Fatal(err)
	}
	if rp["message_id"] != float64(50) || rp["allow_sending_without_reply"] != true {
		t.Errorf("reply_parameters = %v", rp)
	}
	photo := calls[0].Files["photo"]
	if photo.Filename != "a.png" || photo.ContentType != "image/png" || !reflect.DeepEqual(photo.Data, []byte{1, 2, 3}) {
		t.Errorf("photo = %+v", photo)
	}
}

func TestSendMediaGroupAttach(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		return apiReply{Result: []map[string]any{{"message_id": 60, "chat": map[string]any{"id": fakeChatID, "type": "private"}}}}
	})
	file := func(name string) UploadFile {
		return UploadFile{Buffer: []byte{9}, Filename: name, ContentType: "image/png"}
	}
	_, err := bot.SendMediaGroup(context.Background(), fakeChatID, []UploadFile{file("1.png"), file("2.png")},
		&SendMediaExtra{DisableNotification: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	var media []map[string]string
	if err := json.Unmarshal([]byte(calls[0].Fields["media"]), &media); err != nil {
		t.Fatal(err)
	}
	want := []map[string]string{{"media": "attach://file0", "type": "photo"}, {"media": "attach://file1", "type": "photo"}}
	if !reflect.DeepEqual(media, want) {
		t.Errorf("media = %v", media)
	}
	if calls[0].Files["file0"].Filename != "1.png" || calls[0].Files["file1"].Filename != "2.png" {
		t.Errorf("files = %+v", calls[0].Files)
	}
}

func TestUploadErrorSurfaces(t *testing.T) {
	bot, _ := makeBot(t, func(call recordedCall) apiReply {
		return apiReply{Code: 400, Desc: "Bad Request: IMAGE_PROCESS_FAILED"}
	})
	_, err := bot.SendPhoto(context.Background(), 1, UploadFile{Buffer: []byte{1}, Filename: "x.png"}, nil)
	var terr *TelegramError
	if !errors.As(err, &terr) || terr.Code != 400 {
		t.Fatalf("err = %v", err)
	}
}
