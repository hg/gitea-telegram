package main

// Tests use a fake Telegram Bot API server recording calls
// (JSON params and multipart fields/files) and answering per-method.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hg/gitea-telegram/internal/telegram"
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
	if r.Method != http.MethodPost {
		http.Error(w, "expected POST", http.StatusMethodNotAllowed)
		return
	}
	call := recordedCall{Method: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], URL: r.URL.Path}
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

func (c *recordedCall) readBody(r *http.Request) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return json.NewDecoder(r.Body).Decode(&c.Params)
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return err
	}
	c.Fields = map[string]string{}
	c.Files = map[string]recordedFile{}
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
			c.Files[part.FormName()] = recordedFile{Filename: part.FileName(), ContentType: part.Header.Get("Content-Type"), Data: data}
		} else {
			c.Fields[part.FormName()] = string(data)
		}
	}
}

func (f *fakeTelegram) snapshot() []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func makeBot(t *testing.T, responder func(call recordedCall) apiReply) (*telegram.Bot, *fakeTelegram) {
	t.Helper()
	fake := &fakeTelegram{responder: responder}
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(srv.Close)
	return telegram.NewBot("TESTTOKEN", srv.Client(), srv.URL), fake
}

// fakeChatID is an obviously fake Telegram chat id used across tests.
const fakeChatID int64 = 100000000

var testChat = telegram.Chat{ID: fakeChatID, Type: "private"}

func textUpdate(text string, updateID int64) telegram.Update {
	return telegram.Update{UpdateID: updateID, Message: &telegram.Message{MessageID: 10, Chat: testChat, Text: strPtr(text)}}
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

func TestSendMessageParams(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply {
		if call.Method == "answerCallbackQuery" {
			return apiReply{Result: true}
		}
		return msgResult(5)
	})

	_, err := bot.SendMessage(context.Background(), fakeChatID, "hello", &telegram.SendMessageExtra{
		ParseMode:           "HTML",
		LinkPreviewOptions:  &telegram.LinkPreviewOptions{IsDisabled: boolPtr(true)},
		DisableNotification: boolPtr(true),
		ReplyParameters:     &telegram.ReplyParameters{MessageID: 50, AllowSendingWithoutReply: boolPtr(true)},
		ReplyMarkup:         inlineKeyboard([][]telegram.InlineKeyboardButton{{callbackButton("Go", "go 1")}}),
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
	if len(calls) != 1 || calls[0].Method != "sendMessage" {
		t.Fatalf("sendMessage calls = %+v", calls)
	}
	if !reflect.DeepEqual(calls[0].Params, want) {
		t.Errorf("sendMessage params:\n got: %#v\nwant: %#v", calls[0].Params, want)
	}

	if _, err := bot.EditMessageText(context.Background(), fakeChatID, 50, "edited", &telegram.EditMessageTextExtra{ParseMode: "Markdown"}); err != nil {
		t.Fatal(err)
	}
	calls = fake.snapshot()
	wantEdit := map[string]any{"chat_id": float64(fakeChatID), "message_id": float64(50), "text": "edited", "parse_mode": "Markdown"}
	if len(calls) != 2 || calls[1].Method != "editMessageText" {
		t.Fatalf("editMessageText calls = %+v", calls)
	}
	if !reflect.DeepEqual(calls[1].Params, wantEdit) {
		t.Errorf("edit params: got %#v want %#v", calls[1].Params, wantEdit)
	}

	if err := bot.AnswerCallbackQuery(context.Background(), "cb1", nil); err != nil {
		t.Fatal(err)
	}
	calls = fake.snapshot()
	if len(calls) != 3 {
		t.Fatalf("answerCallbackQuery calls = %+v", calls)
	}
	if calls[2].Method != "answerCallbackQuery" || calls[2].Params["callback_query_id"] != "cb1" {
		t.Errorf("answer params: %#v", calls[2].Params)
	}
	if _, present := calls[2].Params["text"]; present {
		t.Errorf("absent text should be omitted, got %v", calls[2].Params["text"])
	}
}

func TestDispatchOtherBotFallthrough(t *testing.T) {
	bot, _ := makeBot(t, func(call recordedCall) apiReply { return msgResult(11) })
	bot.BotInfo = &telegram.BotInfo{ID: 1, Username: "mybot"}
	var seen []string
	bot.Command("subscribe", func(c *telegram.Context) error { seen = append(seen, "command"); return nil })
	bot.OnText(func(c *telegram.Context) error { seen = append(seen, "text:"+*c.Message.Text); return nil })

	bot.HandleUpdate(context.Background(), textUpdate("/subscribe@otherbot", 1))
	bot.HandleUpdate(context.Background(), textUpdate("/subscribe@mybot", 2))
	bot.HandleUpdate(context.Background(), textUpdate("/unknowncmd", 3))
	bot.HandleUpdate(context.Background(), textUpdate("plain text", 4))

	want := []string{"text:/subscribe@otherbot", "command", "text:/unknowncmd", "text:plain text"}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("seen = %v want %v", seen, want)
	}
}

func TestDispatchUnmatchedCallbackNoop(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply { return apiReply{Result: true} })
	called := false
	bot.Action(`toggle (\d+)`, func(c *telegram.Context) error { called = true; return nil })
	bot.HandleUpdate(context.Background(), telegram.Update{UpdateID: 9, CallbackQuery: &telegram.CallbackQuery{
		ID: "cb1", Data: strPtr("something else"), Message: &telegram.Message{MessageID: 50, Chat: testChat},
	}})
	if called {
		t.Fatal("handler should not be called")
	}
	if len(fake.snapshot()) != 0 {
		t.Fatal("no API calls expected")
	}
}

func TestHandleUpdateRecoversPanic(t *testing.T) {
	bot, fake := makeBot(t, func(call recordedCall) apiReply { return msgResult(11) })
	var seenErr string
	bot.OnError(func(c *telegram.Context, err error) {
		seenErr = err.Error()
		_, _ = c.Reply("failed", nil)
	})
	bot.Command("boom", func(c *telegram.Context) error { panic("kaboom") })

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
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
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
				return apiReply{Result: []telegram.Update{textUpdate("hello", 10)}}
			default:
				cancel()
				return apiReply{Result: []telegram.Update{}}
			}
		}
		return apiReply{Result: true}
	})

	var seen []string
	bot.OnText(func(c *telegram.Context) error {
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
	if len(calls) < 2 || calls[0].Method != "getMe" || calls[1].Method != "deleteWebhook" {
		t.Fatalf("startup calls = %+v", calls)
	}
	syncCall := calls[len(calls)-1]
	if syncCall.Method != "getUpdates" || syncCall.Params["offset"] != float64(11) || syncCall.Params["limit"] != float64(1) {
		t.Fatalf("sync call = %+v", syncCall)
	}
}

// A getUpdates call that stalls past the client deadline must be
// retried (parent ctx still alive), not treated as shutdown.
func TestPollingStalledGetUpdatesRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		fake := &fakeTelegram{responder: func(call recordedCall) apiReply {
			switch call.Method {
			case "getMe":
				return apiReply{Result: map[string]any{"id": 1, "username": "mybot"}}
			case "deleteWebhook":
				return apiReply{Result: true}
			case "getUpdates":
				if call.Params["limit"] != float64(1) {
					return apiReply{Result: []telegram.Update{textUpdate("hello", 10)}}
				}
				return apiReply{Result: []telegram.Update{}}
			}
			t.Errorf("unexpected Telegram request: %s", call.URL)
			return apiReply{Code: 400}
		}}
		var firstPoll, retry time.Time
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			if strings.HasSuffix(req.URL.Path, "/getUpdates") {
				if firstPoll.IsZero() {
					firstPoll = time.Now()
					<-req.Context().Done()
					return nil, req.Context().Err()
				}
				if retry.IsZero() {
					retry = time.Now()
				}
			}
			rec := httptest.NewRecorder()
			fake.handler(rec, req)
			return rec.Result(), nil
		})}
		bot := telegram.NewBot("TESTTOKEN", client, "http://telegram.test")
		var seen []string
		bot.OnText(func(c *telegram.Context) error {
			seen = append(seen, *c.Message.Text)
			cancel()
			return nil
		})

		if err := bot.Launch(ctx); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(seen, []string{"hello"}) {
			t.Fatalf("dispatched messages = %q, want a message from the retried poll", seen)
		}
		if delay := retry.Sub(firstPoll); delay != 70*time.Second {
			t.Errorf("retried after %v, want 65s timeout plus 5s backoff", delay)
		}
	})
}

// Shutdown mid-batch: the in-flight handler finishes (its reply is
// delivered despite cancellation), the undispatched remainder is
// not dispatched, and the offset sync confirms only up to the
// dispatched update so the rest is redelivered on the next launch.
func TestPollingStopMidBatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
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
				return apiReply{Result: []telegram.Update{textUpdate("first", 10), textUpdate("second", 11)}}
			}
			return apiReply{Result: []telegram.Update{}}
		}
		return apiReply{Result: true}
	})

	var seen []string
	bot.OnText(func(c *telegram.Context) error {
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
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := bot.Launch(ctx)
	var terr *telegram.Error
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
		telegram.UploadFile{Buffer: []byte{1, 2, 3}, Filename: "a.png", ContentType: "image/png"},
		&telegram.SendMediaExtra{
			ReplyParameters:     &telegram.ReplyParameters{MessageID: 50, AllowSendingWithoutReply: boolPtr(true)},
			DisableNotification: boolPtr(true),
		})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Method != "sendPhoto" {
		t.Fatalf("photo calls = %+v", calls)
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
	file := func(name string) telegram.UploadFile {
		return telegram.UploadFile{Buffer: []byte{9}, Filename: name, ContentType: "image/png"}
	}
	_, err := bot.SendMediaGroup(context.Background(), fakeChatID, []telegram.UploadFile{file("1.png"), file("2.png")},
		&telegram.SendMediaExtra{DisableNotification: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Method != "sendMediaGroup" {
		t.Fatalf("media group calls = %+v", calls)
	}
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
