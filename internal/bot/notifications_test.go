package bot

import (
	"encoding/json"
	"github.com/hg/gitea-telegram/internal/testkit"
	"net/http"
	"strings"
	"testing"

	"github.com/hg/gitea-telegram/internal/store"
	"time"

	tg "github.com/hg/gitea-telegram/internal/telegram"
	"github.com/hg/gitea-telegram/internal/timeoff"
	"github.com/jackc/pgx/v5/pgxpool"
)

func seedNotification(t *testing.T, pool *pgxpool.Pool, comment string) {
	t.Helper()
	testkit.SeedBasic(t, pool)
	testkit.Exec(t, pool, `INSERT INTO public.comment(id, issue_id, poster_id, content)
		VALUES (500, 100, 2, $1)`, comment)
	testkit.Exec(t, pool, `INSERT INTO public.notification(id, user_id, repo_id, issue_id, comment_id, updated_unix)
		VALUES (1, 1, 10, 100, 500, EXTRACT(EPOCH FROM NOW())),
		       (2, 2, 10, 100, 500, EXTRACT(EPOCH FROM NOW()))`)
	testkit.Exec(t, pool, `INSERT INTO telegram.subscription(user_id, chat_id) VALUES (1, 100), (2, 200)`)
}

func assertNotificationStatus(t *testing.T, pool *pgxpool.Pool, id int64, want int) {
	t.Helper()
	var status int
	if err := pool.QueryRow(t.Context(), `SELECT status FROM public.notification WHERE id = $1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != want {
		t.Errorf("notification %d status = %d, want %d", id, status, want)
	}
}

func TestPollDeliversAndRecordsOnlyAllowlistedNotifications(t *testing.T) {
	t.Parallel()
	const uuid = "11111111-1111-1111-1111-111111111111"
	const missingUUID = "22222222-2222-2222-2222-222222222222"
	const attachmentPath = "/acme/widgets/attachments/" + uuid
	const missingPath = "/acme/widgets/attachments/" + missingUUID
	app, telegram, gitea := newTestApp(t, []string{"alice"}, testkit.TelegramOK(), func(req testkit.GiteaRequest) testkit.GiteaReply {
		if req.Method == http.MethodGet && req.Path == attachmentPath {
			return testkit.GiteaReply{ContentType: "text/plain", Body: "attachment bytes"}
		}
		return testkit.GiteaReply{Status: http.StatusNotFound}
	})
	seedNotification(t, app.pool, "**Comment** [missing.txt](attachments/"+missingUUID+") [file.txt](attachments/"+uuid+")")
	testkit.Exec(t, app.pool, `INSERT INTO telegram.token(user_id, token) VALUES (1, 'alice-token')`)
	// Force off-hours so this test is independent of when the suite runs.
	app.timeOff = timeoff.NewSchedule(timeoff.Config{Location: time.UTC})

	app.processNotifications(t.Context())
	app.processNotifications(t.Context())

	calls := telegram.Calls()
	if len(calls) != 2 || calls[0].Method != "sendMessage" || calls[1].Method != "sendDocument" {
		t.Fatalf("want one message and its attachment, got %+v", calls)
	}
	params := calls[0].Params
	if params["chat_id"] != float64(100) || params["parse_mode"] != "HTML" || params["disable_notification"] != true {
		t.Errorf("message params = %v", params)
	}
	text, _ := params["text"].(string)
	if !strings.Contains(text, "<b>Comment</b>") || !strings.Contains(text, "(файл ↓ №2)") {
		t.Errorf("notification did not render the comment and attachment: %q", text)
	}
	assertCallbackButtons(t, calls[0], "startIssue 1 100", "unsubIssue 1 100")

	uploads := calls[1]
	file := uploads.Files["document"]
	if file.Filename != "file.txt" || string(file.Data) != "attachment bytes" {
		t.Errorf("uploaded file = %+v", file)
	}
	var reply tg.ReplyParameters
	if err := json.Unmarshal([]byte(uploads.Fields["reply_parameters"]), &reply); err != nil {
		t.Fatal(err)
	}
	if uploads.Fields["chat_id"] != "100" || uploads.Fields["disable_notification"] != "true" || reply.MessageID != 50 {
		t.Errorf("attachment fields = %v", uploads.Fields)
	}
	downloads := gitea.Calls()
	requested := make(map[string]int)
	for _, download := range downloads {
		if download.Auth != "token svc-token" {
			t.Errorf("download of %s used incorrect authorization", download.Path)
		}
		requested[download.Path]++
	}
	if len(downloads) != 2 || requested[attachmentPath] != 1 || requested[missingPath] != 1 {
		t.Errorf("Gitea download attempts by path = %v", requested)
	}

	assertNotificationStatus(t, app.pool, 1, store.NotificationRead)
	assertNotificationStatus(t, app.pool, 2, store.NotificationUnread)
	issue, found, err := app.store.GetIssueForComment(t.Context(), 50)
	want := store.IssueForComment{Token: "alice-token", Slug: "acme/widgets", IssueIndex: 7}
	if err != nil || !found || *issue != want {
		t.Errorf("reply target = %+v, found=%v, err=%v; want %+v", issue, found, err, want)
	}
}

func TestPollDeliveryFailures(t *testing.T) {
	for _, tc := range []struct {
		name              string
		failedChatCode    int
		addSuccessfulChat bool
		wantFailedSub     int
		wantStatus        int
	}{
		{"retry when no chat received the message", 500, false, 1, store.NotificationUnread},
		{"consume when any chat received the message", 500, true, 1, store.NotificationRead},
		{"remove blocked chat without consuming the notification", 403, false, 0, store.NotificationUnread},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, telegram, _ := newTestApp(t, []string{"alice"}, func(call testkit.TelegramCall) testkit.TelegramReply {
				if call.Method == "sendMessage" && call.Params["chat_id"] == float64(100) {
					return testkit.TelegramReply{Code: tc.failedChatCode, Desc: "delivery failed"}
				}
				return testkit.TelegramOK()(call)
			}, nil)
			seedNotification(t, app.pool, "test comment")
			if tc.addSuccessfulChat {
				testkit.Exec(t, app.pool, `INSERT INTO telegram.subscription(user_id, chat_id) VALUES (1, 101)`)
			}
			if tc.failedChatCode == 403 {
				testkit.Exec(t, app.pool, `INSERT INTO telegram.subscription(user_id, chat_id) VALUES (2, 100)`)
			}

			app.processNotifications(t.Context())
			assertNotificationStatus(t, app.pool, 1, tc.wantStatus)
			app.processNotifications(t.Context())

			attempts := map[float64]int{}
			sends := methodCalls(telegram, "sendMessage")
			for _, call := range sends {
				chatID, _ := call.Params["chat_id"].(float64)
				attempts[chatID]++
			}
			wantFailureAttempts, wantSuccessAttempts := 1, 0
			if tc.wantStatus == store.NotificationUnread && tc.wantFailedSub == 1 {
				wantFailureAttempts = 2
			}
			if tc.addSuccessfulChat {
				wantSuccessAttempts = 1
			}
			if attempts[100] != wantFailureAttempts || attempts[101] != wantSuccessAttempts ||
				len(sends) != wantFailureAttempts+wantSuccessAttempts {
				t.Errorf("send attempts by chat = %v, want %d failed and %d successful attempts", attempts, wantFailureAttempts, wantSuccessAttempts)
			}
			subs, err := app.store.FindSubscriptions(t.Context(), 100)
			if err != nil || len(subs) != tc.wantFailedSub {
				t.Errorf("failed chat subscriptions = %+v, err=%v; want %d", subs, err, tc.wantFailedSub)
			}
			if subs, err := app.store.FindSubscriptions(t.Context(), 200); err != nil || len(subs) != 1 {
				t.Errorf("unrelated chat subscriptions = %+v, err=%v; want one", subs, err)
			}
		})
	}
}

func TestPollLocalizesNotificationsPerChat(t *testing.T) {
	app, fake, gitea := newTestApp(t, []string{"alice"}, func(call testkit.TelegramCall) testkit.TelegramReply {
		if call.Method == "sendMessage" {
			return testkit.MessageResult(1000 + int64(call.Params["chat_id"].(float64)))
		}
		return testkit.TelegramOK()(call)
	}, func(testkit.GiteaRequest) testkit.GiteaReply {
		return testkit.GiteaReply{ContentType: "text/plain", Body: "attachment bytes"}
	})
	seedNotification(t, app.pool, "Please review. [notes.txt](attachments/11111111-1111-1111-1111-111111111111)")
	testkit.Exec(t, app.pool, `UPDATE public."user" SET language = 'de-DE' WHERE id = 1`)
	testkit.Exec(t, app.pool, `INSERT INTO telegram.subscription(user_id, chat_id) VALUES (1, 101)`)

	update := testkit.TextUpdate("/subscribe", 1)
	update.Message.Chat.ID = 101
	update.Message.From = &tg.User{ID: 101, LanguageCode: "en-US"}
	app.bot.HandleUpdate(t.Context(), update)
	app.processNotifications(t.Context())

	sends := methodCalls(fake, "sendMessage")
	if len(sends) != 3 {
		t.Fatalf("want the subscription instructions and two notifications, got %v", sends)
	}
	for _, send := range sends[1:] {
		chatID := send.Params["chat_id"]
		text, _ := send.Params["text"].(string)
		markup, _ := json.Marshal(send.Params["reply_markup"])
		switch chatID {
		case float64(100):
			if !strings.Contains(text, "<b>Комментарий:</b>") || !strings.Contains(text, "(файл ↓ №1)") ||
				!strings.Contains(string(markup), "Начать таймер") {
				t.Errorf("Russian notification: text=%q markup=%s", text, markup)
			}
		case float64(101):
			if !strings.Contains(text, "<b>Comment:</b>") || !strings.Contains(text, "(file ↓ #1)") ||
				!strings.Contains(string(markup), "Start timer") {
				t.Errorf("English notification: text=%q markup=%s", text, markup)
			}
		default:
			t.Errorf("unexpected notification chat %v", chatID)
		}
	}
	if len(gitea.Calls()) != 1 || len(methodCalls(fake, "sendDocument")) != 2 {
		t.Errorf("want one download shared by two deliveries: Gitea=%v, Telegram=%v", gitea.Calls(), fake.Calls())
	}
	assertNotificationStatus(t, app.pool, 1, store.NotificationRead)
}

func TestPollUsesGiteaProfileLanguageWithoutTelegramUpdate(t *testing.T) {
	app, fake, gitea := newTestApp(t, []string{"alice", "bob"}, func(call testkit.TelegramCall) testkit.TelegramReply {
		return testkit.MessageResult(int64(call.Params["chat_id"].(float64)))
	}, nil)
	seedNotification(t, app.pool, "Please review.")
	testkit.Exec(t, app.pool, `UPDATE public."user" SET language = 'en-US' WHERE id = 1`)
	testkit.Exec(t, app.pool, `UPDATE public."user" SET language = 'ru-RU' WHERE id = 2`)

	// The new bot has no remembered Telegram languages.
	app.processNotifications(t.Context())

	sends := methodCalls(fake, "sendMessage")
	if len(sends) != 2 {
		t.Fatalf("want two notifications, got %v", sends)
	}
	want := map[float64]string{100: "<b>Comment:</b>", 200: "<b>Комментарий:</b>"}
	for _, send := range sends {
		chatID, _ := send.Params["chat_id"].(float64)
		text, _ := send.Params["text"].(string)
		event, ok := want[chatID]
		if !ok || !strings.Contains(text, event) {
			t.Errorf("notification for chat %.0f = %q, want event %q", chatID, text, event)
		}
		delete(want, chatID)
	}
	if len(gitea.Calls()) != 0 {
		t.Errorf("profile language should come from the notification query, got Gitea calls %v", gitea.Calls())
	}
}

func TestPollDoesNotResendWhenSavingDeliveredMessageFails(t *testing.T) {
	app, telegram, _ := newTestApp(t, []string{"alice"}, testkit.TelegramOK(), nil)
	seedNotification(t, app.pool, "test comment")
	// The Telegram response's ID already belongs to a different notification.
	testkit.Exec(t, app.pool, `INSERT INTO telegram.message(message_id, chat_id, notification_id) VALUES (50, 200, 2)`)

	app.processNotifications(t.Context())
	app.processNotifications(t.Context())

	if calls := methodCalls(telegram, "sendMessage"); len(calls) != 1 {
		t.Errorf("delivered message was sent %d times, want once", len(calls))
	}
	assertNotificationStatus(t, app.pool, 1, store.NotificationRead)
	var notificationID int64
	if err := app.pool.QueryRow(t.Context(), `SELECT notification_id FROM telegram.message WHERE message_id = 50`).Scan(&notificationID); err != nil {
		t.Fatal(err)
	}
	if notificationID != 2 {
		t.Errorf("existing message mapping changed to notification %d", notificationID)
	}
}

func TestPollAttachmentFailureDoesNotRetryDeliveredText(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     int
		wantSubs int
	}{
		{"rejected file keeps subscription", 400, 1},
		{"blocked bot removes subscription", 403, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, telegram, _ := newTestApp(t, []string{"alice"}, func(call testkit.TelegramCall) testkit.TelegramReply {
				if call.Method == "sendDocument" {
					return testkit.TelegramReply{Code: tc.code, Desc: "upload failed"}
				}
				return testkit.TelegramOK()(call)
			}, func(testkit.GiteaRequest) testkit.GiteaReply {
				return testkit.GiteaReply{ContentType: "text/plain", Body: "data"}
			})
			seedNotification(t, app.pool, "[file.txt](attachments/22222222-2222-2222-2222-222222222222)")

			app.processNotifications(t.Context())
			app.processNotifications(t.Context())

			calls := telegram.Calls()
			if len(calls) != 2 || calls[0].Method != "sendMessage" || calls[1].Method != "sendDocument" {
				t.Errorf("want a successful text send and one failed upload, got %+v", calls)
			}
			assertNotificationStatus(t, app.pool, 1, store.NotificationRead)
			if subs, err := app.store.FindSubscriptions(t.Context(), 100); err != nil || len(subs) != tc.wantSubs {
				t.Errorf("subscriptions after upload failure = %+v, err=%v; want %d", subs, err, tc.wantSubs)
			}
		})
	}
}
