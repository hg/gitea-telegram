package telegram_test

// Tests use a fake Telegram Bot API server recording calls
// (JSON params and multipart fields/files) and answering per-method.

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/hg/gitea-telegram/internal/testkit"
)

func TestCallAPIGetMe(t *testing.T) {
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply {
		return testkit.TelegramReply{Result: map[string]any{"id": 1, "username": "mybot"}}
	})
	me, err := bot.GetMe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if me.ID != 1 || me.Username != "mybot" {
		t.Fatalf("unexpected me: %+v", me)
	}
	calls := fake.Calls()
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
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply {
		if call.Method == "answerCallbackQuery" {
			return testkit.TelegramReply{Result: true}
		}
		return testkit.MessageResult(5)
	})

	_, err := bot.SendMessage(context.Background(), testkit.ChatID, "hello", &telegram.SendMessageExtra{
		ParseMode:           "HTML",
		LinkPreviewOptions:  &telegram.LinkPreviewOptions{IsDisabled: new(true)},
		DisableNotification: new(true),
		ReplyParameters:     &telegram.ReplyParameters{MessageID: 50, AllowSendingWithoutReply: new(true)},
		ReplyMarkup: &telegram.InlineKeyboardMarkup{
			InlineKeyboard: [][]telegram.InlineKeyboardButton{{{Text: "Go", CallbackData: "go 1"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	want := map[string]any{
		"chat_id":              float64(testkit.ChatID),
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

	if _, err := bot.EditMessageText(context.Background(), testkit.ChatID, 50, "edited", &telegram.EditMessageTextExtra{ParseMode: "Markdown"}); err != nil {
		t.Fatal(err)
	}
	calls = fake.Calls()
	wantEdit := map[string]any{"chat_id": float64(testkit.ChatID), "message_id": float64(50), "text": "edited", "parse_mode": "Markdown"}
	if len(calls) != 2 || calls[1].Method != "editMessageText" {
		t.Fatalf("editMessageText calls = %+v", calls)
	}
	if !reflect.DeepEqual(calls[1].Params, wantEdit) {
		t.Errorf("edit params: got %#v want %#v", calls[1].Params, wantEdit)
	}

	if err := bot.AnswerCallbackQuery(context.Background(), "cb1", nil); err != nil {
		t.Fatal(err)
	}
	calls = fake.Calls()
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
	bot, _ := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply { return testkit.MessageResult(11) })
	bot.BotInfo = &telegram.BotInfo{ID: 1, Username: "mybot"}
	var seen []string
	bot.Command("subscribe", func(c *telegram.Context) error { seen = append(seen, "command"); return nil })
	bot.OnText(func(c *telegram.Context) error { seen = append(seen, "text:"+*c.Message.Text); return nil })

	bot.HandleUpdate(context.Background(), testkit.TextUpdate("/subscribe@otherbot", 1))
	bot.HandleUpdate(context.Background(), testkit.TextUpdate("/subscribe@mybot", 2))
	bot.HandleUpdate(context.Background(), testkit.TextUpdate("/unknowncmd", 3))
	bot.HandleUpdate(context.Background(), testkit.TextUpdate("plain text", 4))

	want := []string{"text:/subscribe@otherbot", "command", "text:/unknowncmd", "text:plain text"}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("seen = %v want %v", seen, want)
	}
}

func TestDispatchUnmatchedCallbackNoop(t *testing.T) {
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply { return testkit.TelegramReply{Result: true} })
	called := false
	bot.Action(`toggle (\d+)`, func(c *telegram.Context) error { called = true; return nil })
	bot.HandleUpdate(context.Background(), telegram.Update{UpdateID: 9, CallbackQuery: &telegram.CallbackQuery{
		ID: "cb1", Data: new("something else"), Message: &telegram.Message{MessageID: 50, Chat: testkit.Chat},
	}})
	if called {
		t.Fatal("handler should not be called")
	}
	if len(fake.Calls()) != 0 {
		t.Fatal("no API calls expected")
	}
}

func TestHandleUpdateRecoversPanic(t *testing.T) {
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply { return testkit.MessageResult(11) })
	var seenErr string
	bot.OnError(func(c *telegram.Context, err error) {
		seenErr = err.Error()
		_, _ = c.Reply("failed", nil)
	})
	bot.Command("boom", func(c *telegram.Context) error { panic("kaboom") })

	bot.HandleUpdate(context.Background(), testkit.TextUpdate("/boom", 1)) // must not panic

	if !strings.Contains(seenErr, "kaboom") {
		t.Fatalf("error handler saw %q", seenErr)
	}
	calls := fake.Calls()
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
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply {
		switch call.Method {
		case "getMe":
			return testkit.TelegramReply{Result: map[string]any{"id": 1, "username": "mybot"}}
		case "deleteWebhook":
			return testkit.TelegramReply{Result: true}
		case "sendMessage":
			return testkit.MessageResult(99)
		case "getUpdates":
			if call.Params["limit"] == float64(1) {
				return testkit.TelegramReply{Result: []any{}}
			}
			mu.Lock()
			pollCalls++
			n := pollCalls
			offsets = append(offsets, call.Params["offset"])
			mu.Unlock()
			switch n {
			case 1:
				zero := int64(0)
				return testkit.TelegramReply{Code: 500, Desc: "Internal Server Error", Retry: &zero}
			case 2:
				return testkit.TelegramReply{Result: []telegram.Update{testkit.TextUpdate("hello", 10)}}
			default:
				cancel()
				return testkit.TelegramReply{Result: []telegram.Update{}}
			}
		}
		return testkit.TelegramReply{Result: true}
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
	calls := fake.Calls()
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
		fake := testkit.NewTelegram(func(call testkit.TelegramCall) testkit.TelegramReply {
			switch call.Method {
			case "getMe":
				return testkit.TelegramReply{Result: map[string]any{"id": 1, "username": "mybot"}}
			case "deleteWebhook":
				return testkit.TelegramReply{Result: true}
			case "getUpdates":
				if call.Params["limit"] != float64(1) {
					return testkit.TelegramReply{Result: []telegram.Update{testkit.TextUpdate("hello", 10)}}
				}
				return testkit.TelegramReply{Result: []telegram.Update{}}
			}
			t.Errorf("unexpected Telegram request: %s", call.URL)
			return testkit.TelegramReply{Code: 400}
		})
		var firstPoll, retry time.Time
		client := &http.Client{Transport: testkit.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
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
			fake.ServeHTTP(rec, req)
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
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply {
		switch call.Method {
		case "getMe":
			return testkit.TelegramReply{Result: map[string]any{"id": 1, "username": "mybot"}}
		case "deleteWebhook":
			return testkit.TelegramReply{Result: true}
		case "sendMessage":
			return testkit.MessageResult(99)
		case "getUpdates":
			if call.Params["limit"] == float64(1) {
				return testkit.TelegramReply{Result: []any{}}
			}
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			if n == 1 {
				return testkit.TelegramReply{Result: []telegram.Update{testkit.TextUpdate("first", 10), testkit.TextUpdate("second", 11)}}
			}
			return testkit.TelegramReply{Result: []telegram.Update{}}
		}
		return testkit.TelegramReply{Result: true}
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
	for _, c := range fake.Calls() {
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
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply {
		switch call.Method {
		case "getMe":
			return testkit.TelegramReply{Result: map[string]any{"id": 1, "username": "mybot"}}
		case "deleteWebhook":
			return testkit.TelegramReply{Result: true}
		default:
			return testkit.TelegramReply{Code: 409, Desc: "Conflict: terminated by other getUpdates request"}
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := bot.Launch(ctx)
	var terr *telegram.Error
	if !errors.As(err, &terr) || terr.Code != 409 {
		t.Fatalf("err = %v", err)
	}
	for _, c := range fake.Calls() {
		if c.Method == "getUpdates" && c.Params["limit"] == float64(1) {
			t.Fatal("offset sync must not run after 409")
		}
	}
	polls := 0
	for _, c := range fake.Calls() {
		if c.Method == "getUpdates" {
			polls++
		}
	}
	if polls != 1 {
		t.Fatalf("poll calls = %d", polls)
	}
}

func TestSendPhotoMultipart(t *testing.T) {
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply { return testkit.MessageResult(60) })
	_, err := bot.SendPhoto(context.Background(), testkit.ChatID,
		telegram.UploadFile{Buffer: []byte{1, 2, 3}, Filename: "a.png", ContentType: "image/png"},
		&telegram.SendMediaExtra{
			ReplyParameters:     &telegram.ReplyParameters{MessageID: 50, AllowSendingWithoutReply: new(true)},
			DisableNotification: new(true),
		})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	if len(calls) != 1 || calls[0].Method != "sendPhoto" {
		t.Fatalf("photo calls = %+v", calls)
	}
	if calls[0].Fields["chat_id"] != strconv.FormatInt(testkit.ChatID, 10) || calls[0].Fields["disable_notification"] != "true" {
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
	bot, fake := testkit.NewTelegramBot(t, func(call testkit.TelegramCall) testkit.TelegramReply {
		return testkit.TelegramReply{Result: []map[string]any{{"message_id": 60, "chat": map[string]any{"id": testkit.ChatID, "type": "private"}}}}
	})
	file := func(name string) telegram.UploadFile {
		return telegram.UploadFile{Buffer: []byte{9}, Filename: name, ContentType: "image/png"}
	}
	_, err := bot.SendMediaGroup(context.Background(), testkit.ChatID, []telegram.UploadFile{file("1.png"), file("2.png")},
		&telegram.SendMediaExtra{DisableNotification: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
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
