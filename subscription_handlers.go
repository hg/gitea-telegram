package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/hg/gitea-telegram/internal/telegram"
)

const settingNotifyAlways = "notify_always"

func (a *App) subscribeUser(ctx context.Context, authToken string, chatID int64) error {
	user, err := a.gitea.GetUser(ctx, authToken)
	if err != nil {
		return err
	}
	username := user.UsernameOrLogin()
	if username == "" ||
		(a.cfg.AllowedUsernames != nil && !allowedContains(a.cfg.AllowedUsernames, strings.ToLower(username))) {
		_, err := a.bot.SendMessage(ctx, chatID, a.cfg.Messages.userNotFound, nil)
		return err
	}

	// Subscribing is idempotent: an existing subscription must not
	// abort the flow, otherwise re-subscribing can never repair a
	// stale/revoked token stored in telegram.token (every API call
	// with it fails, but the user is told they are subscribed).
	if _, err := a.store.AddSubscription(ctx, user.ID, chatID); err != nil {
		return err
	}

	resp, err := a.gitea.CreateToken(ctx, a.cfg.GiteaAuthBasic, username,
		fmt.Sprintf("telegram-notifications-%s", randomID(8)))
	if err != nil {
		return err
	}
	token := resp.SHA1
	if token == "" {
		_, err := a.bot.SendMessage(ctx, chatID, a.cfg.Messages.tokenCreationFailed, nil)
		return err
	}

	if err := a.store.FixTokenOwner(ctx, user.ID, token); err != nil {
		return err
	}
	if _, err := a.store.SaveToken(ctx, user.ID, token); err != nil {
		return err
	}

	_, err = a.bot.SendMessage(ctx, chatID, a.cfg.Messages.subscribed(userMessage{Username: username}), &telegram.SendMessageExtra{ParseMode: "Markdown"})
	return err
}

func (a *App) listUnsubscribeUsers(c *telegram.Context) error {
	users, err := a.store.FindSubscriptions(c.Ctx, c.Chat.ID)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		_, err := c.Reply(a.cfg.Messages.noUsersToUnsub, nil)
		return err
	}
	buttons := make([][]telegram.InlineKeyboardButton, len(users))
	for i, u := range users {
		buttons[i] = []telegram.InlineKeyboardButton{callbackButton(u.UserName, fmt.Sprintf("%s %d", actionUnsubUser, u.UserID))}
	}
	_, err = c.Reply(a.cfg.Messages.chooseUserToUnsub, &telegram.SendMessageExtra{ReplyMarkup: inlineKeyboard(buttons)})
	return err
}

func (a *App) unsubscribeUser(c *telegram.Context) error {
	if err := c.AnswerCbQuery(); err != nil {
		return err
	}
	userID := parseMatchInt(c.Match[1])
	if c.Chat == nil {
		return fmt.Errorf("chat id is empty")
	}
	ok, err := a.store.UnsubscribeUser(c.Ctx, userID, c.Chat.ID)
	if err != nil {
		return err
	}
	if ok {
		_, err := c.Reply(a.cfg.Messages.unsubSuccess, nil)
		return err
	}
	_, err = c.Reply(a.cfg.Messages.unsubNotFound, nil)
	return err
}

func (a *App) startSubscription(c *telegram.Context) error {
	startURL := fmt.Sprintf("%s/%d", a.cfg.OAuthStartURL, c.Chat.ID)
	_, err := c.Reply(a.cfg.Messages.loginOAuth(linkMessage{URL: startURL}), &telegram.SendMessageExtra{
		LinkPreviewOptions: &telegram.LinkPreviewOptions{IsDisabled: boolPtr(true)},
		ParseMode:          "Markdown",
	})
	return err
}

func (a *App) toggleSetting(c *telegram.Context) error {
	if err := c.AnswerCbQuery(); err != nil {
		return err
	}
	if c.Chat == nil {
		return fmt.Errorf("chat id is empty")
	}
	chatID := c.Chat.ID
	userID := parseMatchInt(c.Match[1])
	setting := c.Match[2]
	if chatID == 0 || userID == 0 || setting == "" {
		return fmt.Errorf("invalid setting toggle %d %s", userID, setting)
	}
	switch setting {
	case settingNotifyAlways:
		result, err := a.store.ToggleNotifyAlways(c.Ctx, chatID, userID)
		if err != nil {
			return err
		}
		if result == nil {
			_, err := c.Reply(a.cfg.Messages.settingToggleFailed, nil)
			return err
		}
		if *result {
			_, err := c.Reply(a.cfg.Messages.timeOffNotificationsEnabled, nil)
			return err
		}
		_, err = c.Reply(a.cfg.Messages.timeOffNotificationsDisabled, nil)
		return err
	default:
		_, err := c.Reply(a.cfg.Messages.unknownSetting, nil)
		return err
	}
}

func (a *App) settingsForUser(c *telegram.Context) error {
	if err := c.AnswerCbQuery(); err != nil {
		return err
	}
	userID := parseMatchInt(c.Match[1])
	if userID == 0 {
		return fmt.Errorf("user id not set")
	}
	return a.subscriptionSettings(c, userID)
}

func (a *App) settings(c *telegram.Context) error {
	subs, err := a.store.FindSubscriptions(c.Ctx, c.Chat.ID)
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		_, err := c.Reply(a.cfg.Messages.noSubscriptions, nil)
		return err
	}
	if len(subs) == 1 {
		return a.subscriptionSettings(c, subs[0].UserID)
	}
	keys := make([][]telegram.InlineKeyboardButton, len(subs))
	for i, sub := range subs {
		keys[i] = []telegram.InlineKeyboardButton{callbackButton("@"+sub.UserName, fmt.Sprintf("%s %d", actionSettingsUser, sub.UserID))}
	}
	_, err = c.Reply(a.cfg.Messages.chooseSubscription, &telegram.SendMessageExtra{ReplyMarkup: inlineKeyboard(keys)})
	return err
}

func (a *App) subscriptionSettings(c *telegram.Context, userID int64) error {
	user, found, err := a.store.GetUser(c.Ctx, userID)
	if err != nil {
		return err
	}
	if !found {
		_, err := c.Reply(a.cfg.Messages.userNotFound, nil)
		return err
	}
	_, err = c.Reply(a.cfg.Messages.userSettings(userMessage{Username: user.Name}), &telegram.SendMessageExtra{
		ReplyMarkup: inlineKeyboard([][]telegram.InlineKeyboardButton{
			{callbackButton(a.cfg.Messages.timeOffNotifications, fmt.Sprintf("%s %d %s", actionToggle, userID, settingNotifyAlways))},
		}),
	})
	return err
}
