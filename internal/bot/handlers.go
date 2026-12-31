package bot

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/telegram"
)

const (
	cmdHelp        = "help"
	cmdSubscribe   = "subscribe"
	cmdUnsubscribe = "unsubscribe"
	cmdSettings    = "settings"

	actionDeleteComment = "deleteComment"
	actionStartIssue    = "startIssue"
	actionStopIssue     = "stopIssue"
	actionUnsubIssue    = "unsubIssue"
	actionUnsubUser     = "unsubUser"
	actionToggle        = "toggle"
	actionSettingsUser  = "settings-user"
)

func callbackButton(text, data string) telegram.InlineKeyboardButton {
	return telegram.InlineKeyboardButton{Text: text, CallbackData: data}
}

func inlineKeyboard(rows [][]telegram.InlineKeyboardButton) *telegram.InlineKeyboardMarkup {
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func issueButton(text, action string, userID, issueID int64) telegram.InlineKeyboardButton {
	return callbackButton(text, fmt.Sprintf("%s %d %d", action, userID, issueID))
}

func commands(messages *localization.Catalog) []telegram.BotCommand {
	return []telegram.BotCommand{
		{Command: cmdHelp, Description: messages.HelpDescription},
		{Command: cmdSubscribe, Description: messages.SubscribeDescription},
		{Command: cmdUnsubscribe, Description: messages.UnsubscribeDescription},
		{Command: cmdSettings, Description: messages.SettingsDescription},
	}
}

func (a *Bot) RegisterCommands(ctx context.Context) {
	if err := a.bot.SetMyCommands(ctx, commands(a.cfg.Messages), ""); err != nil {
		slog.Error("could not set default bot commands", "error", err)
	}
	for _, language := range localization.Languages() {
		messages := localization.ForProfile(language, a.cfg.Messages)
		if err := a.bot.SetMyCommands(ctx, commands(messages), language); err != nil {
			slog.Error("could not set bot commands", "language", language, "error", err)
		}
	}
}

func (a *Bot) getHelp(c *telegram.Context) error {
	messages := a.messages(c)
	commands, err := c.Bot.GetMyCommands(c.Ctx, messages.Language())
	if err != nil {
		return err
	}
	_, err = c.Reply(messages.Help(commands), nil)
	return err
}

func parseMatchInt(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func (a *Bot) registerHandlers() {
	bot := a.bot
	bot.BeforeDispatch(a.rememberLanguage)

	bot.OnError(func(c *telegram.Context, orig error) {
		slog.Error("response handler failed", "error", orig)
		if _, err := c.Reply(a.messages(c).RequestFailed, nil); err != nil {
			slog.Error("could not send error notification", "error", err)
		}
	})

	bot.Command(cmdHelp, a.getHelp)
	bot.Start(a.getHelp)

	bot.Action(actionDeleteComment+` (\d+)`, a.deleteComment)
	bot.Action(actionStopIssue+` (\d+) (\d+)`, a.stopIssue)
	bot.Action(actionStartIssue+` (\d+) (\d+)`, a.startIssue)
	bot.Action(actionUnsubIssue+` (\d+) (\d+)`, a.unsubscribeIssue)
	bot.Command(cmdUnsubscribe, a.listUnsubscribeUsers)
	bot.Action(actionUnsubUser+` (\d+)`, a.unsubscribeUser)
	bot.Command(cmdSubscribe, a.startSubscription)
	bot.Action(actionToggle+` (\d+) (\w+)`, a.toggleSetting)
	bot.Action(actionSettingsUser+` (\d+)`, a.settingsForUser)
	bot.Command(cmdSettings, a.settings)
	bot.OnEditedMessage(a.editComment)
	bot.OnText(a.postComment)
}
