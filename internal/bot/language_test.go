package bot

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/hg/gitea-telegram/internal/telegram"
	"github.com/hg/gitea-telegram/internal/testkit"
)

func TestProfileLanguageOnMessagesEditsAndCallbacks(t *testing.T) {
	app, fake, _ := newHTTPTestApp(t, nil, nil, testkit.TelegramOK(), nil)
	for _, tc := range []struct {
		update string
		reply  string
		cached string
	}{
		{`{"message":{"chat":{"id":42,"type":"private"},"from":{"id":42,"language_code":"en-GB"},"text":"hello"}}`,
			"Reply to a notification to post a comment.", "en"},
		{`{"edited_message":{"message_id":1,"chat":{"id":42,"type":"private"},"from":{"id":42},"text":""}}`,
			"You sent an empty message.", "en"},
		{`{"callback_query":{"id":"x","from":{"id":42,"language_code":"ru-RU"},"data":"toggle 1 unknown","message":{"chat":{"id":42,"type":"private"},"from":{"id":100,"language_code":"en"}}}}`,
			"Неизвестная настройка.", "ru"},
		{`{"edited_message":{"message_id":1,"chat":{"id":42,"type":"private"},"from":{"id":42,"language_code":"en"},"text":""}}`,
			"You sent an empty message.", "en"},
		{`{"message":{"chat":{"id":42,"type":"private"},"from":{"id":42,"language_code":"de"},"text":"hello"}}`,
			"Вы не выбрали сообщение, на которое желаете ответить.", "ru"},
		{`{"message":{"chat":{"id":-99,"type":"group"},"from":{"id":42,"language_code":"en"},"text":"hello"}}`,
			"Reply to a notification to post a comment.", "ru"},
	} {
		var update telegram.Update
		if err := json.Unmarshal([]byte(tc.update), &update); err != nil {
			t.Fatal(err)
		}
		app.bot.HandleUpdate(t.Context(), update)

		calls := sendTexts(fake)
		if len(calls) == 0 || calls[len(calls)-1] != tc.reply {
			t.Fatalf("replies = %q, want last reply %q for %s", calls, tc.reply, tc.update)
		}
		if got := app.ChatMessages(42).Language(); got != tc.cached {
			t.Errorf("remembered language = %q, want %q for %s", got, tc.cached, tc.update)
		}
	}
	if got := app.ChatMessages(-99).Language(); got != "ru" {
		t.Errorf("group notification language = %q, want fallback", got)
	}
	update := testkit.TextUpdate("hello", 1)
	update.Message.From = &telegram.User{ID: testkit.ChatID, LanguageCode: "en"}
	app.bot.HandleUpdate(t.Context(), update)
	if got := app.ChatMessages(testkit.ChatID).Language(); got != "en" {
		t.Fatalf("language before restart = %q, want en", got)
	}
	restarted, _, _ := newHTTPTestApp(t, nil, nil, testkit.TelegramOK(), nil)
	if got := restarted.ChatMessages(testkit.ChatID).Language(); got != "ru" {
		t.Errorf("language after restart = %q, want fallback", got)
	}
}

func TestLocalizedCommandMenusAndHelp(t *testing.T) {
	app, fake, _ := newHTTPTestApp(t, nil, nil, func(call testkit.TelegramCall) testkit.TelegramReply {
		switch call.Method {
		case "setMyCommands":
			return testkit.TelegramReply{Result: true}
		case "getMyCommands":
			return testkit.TelegramReply{Result: []telegram.BotCommand{{Command: "help", Description: "Show help"}}}
		default:
			return testkit.TelegramOK()(call)
		}
	}, nil)
	app.RegisterCommands(t.Context())
	descriptions := map[string]string{"": "получить справку", "ru": "получить справку", "en": "Show help"}
	for _, call := range methodCalls(fake, "setMyCommands") {
		language, _ := call.Params["language_code"].(string)
		list, _ := call.Params["commands"].([]any)
		if len(list) != 4 {
			t.Fatalf("commands = %v", list)
		}
		help, _ := list[0].(map[string]any)
		if help["command"] != "help" || help["description"] != descriptions[language] {
			t.Errorf("commands for %q = %v", language, list)
		}
		delete(descriptions, language)
	}
	if len(descriptions) != 0 {
		t.Fatalf("missing command menus: %v", descriptions)
	}

	update := testkit.TextUpdate("/help", 1)
	update.Message.From = &telegram.User{ID: testkit.ChatID, LanguageCode: "EN-us"}
	app.bot.HandleUpdate(t.Context(), update)
	if calls := methodCalls(fake, "getMyCommands"); len(calls) != 1 || calls[0].Params["language_code"] != "en" {
		t.Errorf("English help requested commands with %v", calls)
	}
	if texts := sendTexts(fake); !slices.Equal(texts, []string{"/help — Show help\n"}) {
		t.Errorf("help = %q", texts)
	}
}
