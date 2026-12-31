package bot

import (
	"encoding/json"
	"github.com/hg/gitea-telegram/internal/testkit"
	"net/http"
	"slices"
	"testing"

	"github.com/hg/gitea-telegram/internal/gitea"
	tg "github.com/hg/gitea-telegram/internal/telegram"
)

func newHandlerApp(t *testing.T, giteaResponder func(testkit.GiteaRequest) testkit.GiteaReply) (*testApp, *testkit.Telegram, *testkit.Gitea) {
	t.Helper()
	app, telegram, gitea := newTestApp(t, nil, testkit.TelegramOK(), giteaResponder)
	return app, telegram, gitea
}

func cbUpdate(data string, chatID int64) tg.Update {
	return tg.Update{CallbackQuery: &tg.CallbackQuery{
		ID:      "cb1",
		Data:    new(data),
		Message: &tg.Message{MessageID: 50, Chat: tg.Chat{ID: chatID, Type: "private"}},
	}}
}

func methodCalls(fake *testkit.Telegram, method string) []testkit.TelegramCall {
	var out []testkit.TelegramCall
	for _, call := range fake.Calls() {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func sendTexts(fake *testkit.Telegram) []string {
	var texts []string
	for _, call := range methodCalls(fake, "sendMessage") {
		text, _ := call.Params["text"].(string)
		texts = append(texts, text)
	}
	return texts
}

func assertCallbackButtons(t *testing.T, call testkit.TelegramCall, want ...string) []string {
	t.Helper()
	raw, err := json.Marshal(call.Params["reply_markup"])
	if err != nil {
		t.Fatal(err)
	}
	var keyboard tg.InlineKeyboardMarkup
	if err := json.Unmarshal(raw, &keyboard); err != nil {
		t.Fatalf("decode keyboard %s: %v", raw, err)
	}
	var data []string
	for _, row := range keyboard.InlineKeyboard {
		for _, button := range row {
			data = append(data, button.CallbackData)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(data)), slices.Sorted(slices.Values(want))) {
		t.Fatalf("%s buttons = %v, want %v", call.Method, data, want)
	}
	return data
}

func TestReplyEditAndDeleteGiteaComment(t *testing.T) {
	t.Parallel()
	const issueComments = "/api/v1/repos/acme/widgets/issues/7/comments"
	const commentPath = "/api/v1/repos/acme/widgets/issues/comments/77"
	const commentURL = "https://gitea.test/acme/widgets/issues/7#issuecomment-77"
	const saved = "Комментарий [опубликован](" + commentURL + ").\nЕго можно изменить, отредактировав ваше сообщение выше."
	const edited = "Комментарий [обновлён](" + commentURL + ")."
	app, telegram, gitea := newHandlerApp(t, func(req testkit.GiteaRequest) testkit.GiteaReply {
		switch {
		case req.Method == http.MethodPost && req.Path == issueComments:
			return testkit.GiteaJSON(201, gitea.GiteaCommentResponse{ID: 77, HTMLURL: commentURL})
		case req.Method == http.MethodPatch && req.Path == commentPath:
			return testkit.GiteaJSON(200, gitea.GiteaCommentResponse{ID: 77, HTMLURL: commentURL})
		case req.Method == http.MethodDelete && req.Path == commentPath:
			return testkit.GiteaReply{Status: 204}
		}
		return testkit.GiteaReply{Status: 404}
	})
	testkit.SeedBasic(t, app.pool)
	// The fake Gitea response refers to comment 77 and its notification to Bob.
	testkit.Exec(t, app.pool, `INSERT INTO public.comment(id, issue_id, poster_id, content) VALUES (77, 100, 1, 'hello')`)
	testkit.Exec(t, app.pool, `INSERT INTO public.notification(id, user_id, repo_id, issue_id, comment_id, updated_unix)
		VALUES (1, 1, 10, 100, NULL, 1), (2, 2, 10, 100, 77, 1)`)
	testkit.Exec(t, app.pool, `INSERT INTO telegram.message(message_id, chat_id, notification_id) VALUES (10, $1, 1)`, testkit.ChatID)
	testkit.Exec(t, app.pool, `INSERT INTO telegram.token(user_id, token) VALUES (1, 'alice-token'), (2, 'bob-token')`)

	update := testkit.TextUpdate("  hello  ", 1)
	update.Message.MessageID = 20
	update.Message.ReplyToMessage = &tg.Message{MessageID: 10}
	app.bot.HandleUpdate(t.Context(), update)
	edits := methodCalls(telegram, "editMessageText")
	if len(edits) != 1 || edits[0].Params["text"] != saved+"\nУведомления получат: `bob`." ||
		edits[0].Params["message_id"] != float64(50) {
		t.Fatalf("comment confirmation edit = %+v", edits)
	}
	deleteButton := assertCallbackButtons(t, edits[0], "deleteComment 77")[0]

	app.bot.HandleUpdate(t.Context(), tg.Update{EditedMessage: &tg.Message{
		MessageID: 20, Chat: testkit.Chat, Text: new("  edited text  "),
	}})
	app.bot.HandleUpdate(t.Context(), cbUpdate(deleteButton, testkit.ChatID))

	calls := gitea.Calls()
	if len(calls) != 3 {
		t.Fatalf("want POST, PATCH and DELETE in Gitea, got %+v", calls)
	}
	for i, want := range []struct{ method, path, body string }{
		{http.MethodPost, issueComments, "hello"},
		{http.MethodPatch, commentPath, "edited text"},
		{http.MethodDelete, commentPath, ""},
	} {
		call := calls[i]
		if call.Method != want.method || call.Path != want.path || call.Auth != "token alice-token" {
			t.Errorf("Gitea call %d = %+v, want %s %s with the commenter's token", i, call, want.method, want.path)
		}
		if want.body != "" {
			var body map[string]string
			if err := json.Unmarshal(call.Body, &body); err != nil || body["body"] != want.body {
				t.Errorf("%s comment body = %s, err=%v; want %q", want.method, call.Body, err, want.body)
			}
		}
	}
	if texts := sendTexts(telegram); !slices.Equal(texts, []string{saved, edited}) {
		t.Errorf("comment confirmations = %q", texts)
	}
	edits = methodCalls(telegram, "editMessageText")
	if len(edits) != 2 || edits[1].Params["text"] != "Комментарий удалён." {
		t.Errorf("comment deletion confirmation = %+v", edits)
	}
}

func TestReplyDoesNotPostWithoutNotificationMapping(t *testing.T) {
	app, telegram, gitea := newHandlerApp(t, nil)
	update := testkit.TextUpdate("hello", 1)
	update.Message.ReplyToMessage = &tg.Message{MessageID: 999}
	app.bot.HandleUpdate(t.Context(), update)

	if texts := sendTexts(telegram); !slices.Equal(texts, []string{"На это сообщение нельзя ответить."}) {
		t.Errorf("replies = %q", texts)
	}
	if calls := gitea.Calls(); len(calls) != 0 {
		t.Errorf("Gitea called for unrelated reply: %+v", calls)
	}
}

func TestHelpListsTelegramCommands(t *testing.T) {
	app, telegram, _ := newHTTPTestApp(t, nil, nil, func(call testkit.TelegramCall) testkit.TelegramReply {
		if call.Method == "getMyCommands" {
			return testkit.TelegramReply{Result: []map[string]string{
				{"command": "subscribe", "description": "subscribe to notifications"},
				{"command": "settings", "description": "change settings"},
			}}
		}
		return testkit.TelegramOK()(call)
	}, nil)
	app.bot.HandleUpdate(t.Context(), testkit.TextUpdate("/help", 1))

	want := []string{"/subscribe — subscribe to notifications\n/settings — change settings\n"}
	if texts := sendTexts(telegram); !slices.Equal(texts, want) {
		t.Errorf("help reply = %q, want %q", texts, want)
	}
}

func TestStopwatchButtons(t *testing.T) {
	app, telegram, gitea := newHandlerApp(t, func(testkit.GiteaRequest) testkit.GiteaReply {
		return testkit.GiteaReply{Status: 204}
	})
	testkit.SeedBasic(t, app.pool)
	testkit.Exec(t, app.pool, `INSERT INTO telegram.token(user_id, token) VALUES (1, 'alice-token')`)

	app.bot.HandleUpdate(t.Context(), cbUpdate("startIssue 1 100", testkit.ChatID))
	started := methodCalls(telegram, "sendMessage")
	if len(started) != 1 || started[0].Params["text"] != "Вы начали выполнение задачи 'Something broke'." {
		t.Fatalf("start confirmation = %+v", started)
	}
	stopButton := assertCallbackButtons(t, started[0], "stopIssue 1 100")[0]
	app.bot.HandleUpdate(t.Context(), cbUpdate(stopButton, testkit.ChatID))
	stopped := methodCalls(telegram, "sendMessage")
	if len(stopped) != 2 || stopped[1].Params["text"] != "Вы остановили выполнение задачи 'Something broke'." {
		t.Fatalf("stop confirmation = %+v", stopped)
	}
	assertCallbackButtons(t, stopped[1], "startIssue 1 100")

	calls := gitea.Calls()
	if len(calls) != 2 {
		t.Fatalf("stopwatch calls = %+v", calls)
	}
	for i, action := range []string{"start", "stop"} {
		if call := calls[i]; call.Method != http.MethodPost || call.Auth != "token alice-token" ||
			call.Path != "/api/v1/repos/acme/widgets/issues/7/stopwatch/"+action {
			t.Errorf("stopwatch %s request = %+v", action, call)
		}
	}
}

func TestUnsubscribeIssueFallsBackToDatabase(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response int
		watching bool
	}{
		{"API success leaves fallback unused", 204, true},
		{"API failure updates existing watch", 500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, telegram, gitea := newHandlerApp(t, func(testkit.GiteaRequest) testkit.GiteaReply {
				return testkit.GiteaReply{Status: tc.response}
			})
			testkit.SeedBasic(t, app.pool)
			testkit.Exec(t, app.pool, `INSERT INTO telegram.token(user_id, token) VALUES (1, 'alice-token')`)
			testkit.Exec(t, app.pool, `INSERT INTO public.issue_watch(user_id, issue_id, is_watching, created_unix, updated_unix)
				VALUES (1, 100, TRUE, 1, 1), (2, 100, TRUE, 1, 1)`)

			app.bot.HandleUpdate(t.Context(), cbUpdate("unsubIssue 1 100", testkit.ChatID))

			calls := gitea.Calls()
			if len(calls) != 1 || calls[0].Method != http.MethodDelete || calls[0].Auth != "token alice-token" ||
				calls[0].Path != "/api/v1/repos/acme/widgets/issues/7/subscriptions/alice" {
				t.Errorf("issue unsubscribe calls = %+v", calls)
			}
			for i, want := range []bool{tc.watching, true} {
				userID := i + 1
				var watching bool
				err := app.pool.QueryRow(t.Context(), `SELECT is_watching FROM public.issue_watch WHERE user_id=$1 AND issue_id=100`, userID).Scan(&watching)
				if err != nil || watching != want {
					t.Errorf("watch for user %d = %v, err=%v; want %v", userID, watching, err, want)
				}
			}
			if texts := sendTexts(telegram); !slices.Equal(texts, []string{"Вы успешно отписались от получения уведомлений по задаче 'Something broke'."}) {
				t.Errorf("unsubscribe confirmation = %q", texts)
			}
		})
	}
}

func TestChatSettingsAndUnsubscribeAffectOnlySelectedSubscription(t *testing.T) {
	const otherChat = 200
	app, telegram, _ := newHandlerApp(t, nil)
	testkit.SeedBasic(t, app.pool)
	testkit.Exec(t, app.pool, `INSERT INTO telegram.subscription(user_id, chat_id)
		VALUES (1, $1), (2, $1), (1, $2)`, testkit.ChatID, otherChat)

	app.bot.HandleUpdate(t.Context(), testkit.TextUpdate("/settings", 1))
	settings := methodCalls(telegram, "sendMessage")
	if len(settings) != 1 || settings[0].Params["text"] != "Выберите подписку." {
		t.Fatalf("settings menu = %+v", settings)
	}
	assertCallbackButtons(t, settings[0], "settings-user 1", "settings-user 2")
	app.bot.HandleUpdate(t.Context(), cbUpdate("settings-user 1", testkit.ChatID))
	settings = methodCalls(telegram, "sendMessage")
	if len(settings) != 2 || settings[1].Params["text"] != "Настройки подписки alice" {
		t.Fatalf("user settings = %+v", settings)
	}
	toggle := assertCallbackButtons(t, settings[1], "toggle 1 notify_always")[0]
	app.bot.HandleUpdate(t.Context(), cbUpdate(toggle, testkit.ChatID))

	assertSubscriptions := func(chatID int64, want map[int64]bool) {
		t.Helper()
		subs, err := app.store.FindSubscriptions(t.Context(), chatID)
		if err != nil || len(subs) != len(want) {
			t.Fatalf("chat %d subscriptions = %+v, err=%v; want %v", chatID, subs, err, want)
		}
		for _, sub := range subs {
			if enabled, ok := want[sub.UserID]; !ok || sub.NotifyAlways != enabled {
				t.Errorf("chat %d subscription = %+v; want %v", chatID, sub, want)
			}
		}
	}
	assertSubscriptions(testkit.ChatID, map[int64]bool{1: false, 2: true})
	assertSubscriptions(otherChat, map[int64]bool{1: true})

	app.bot.HandleUpdate(t.Context(), cbUpdate(toggle, testkit.ChatID))
	assertSubscriptions(testkit.ChatID, map[int64]bool{1: true, 2: true})

	app.bot.HandleUpdate(t.Context(), testkit.TextUpdate("/unsubscribe", 2))
	menu := methodCalls(telegram, "sendMessage")
	if len(menu) != 5 || menu[2].Params["text"] != "Вы больше не будете получать уведомления в нерабочее время." ||
		menu[3].Params["text"] != "Вы подписались на получение уведомлений в нерабочее время." ||
		menu[4].Params["text"] != "Выберите пользователя, от которого желаете отписаться." {
		t.Fatalf("toggle confirmation and unsubscribe menu = %+v", menu)
	}
	assertCallbackButtons(t, menu[4], "unsubUser 1", "unsubUser 2")
	app.bot.HandleUpdate(t.Context(), cbUpdate("unsubUser 1", testkit.ChatID))
	assertSubscriptions(testkit.ChatID, map[int64]bool{2: true})
	assertSubscriptions(otherChat, map[int64]bool{1: true})
	if texts := sendTexts(telegram); len(texts) != 6 || texts[5] != "Вы успешно отписались от оповещений." {
		t.Errorf("unsubscribe confirmation = %q", texts)
	}
}
