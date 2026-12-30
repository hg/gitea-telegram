package main

// Bot command/action/text handlers and the /subscribe OAuth
// completion flow. subscribeUser is shared with the auth server
// (auth.go).

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

func (a *App) subscribeUser(ctx context.Context, authToken string, chatID int64) error {
	user, err := a.gitea.GetUser(ctx, authToken)
	if err != nil {
		return err
	}
	username := user.UsernameOrLogin()
	if username == "" ||
		(a.cfg.AllowedUsernames != nil && !allowedContains(a.cfg.AllowedUsernames, strings.ToLower(username))) {
		_, err := a.bot.SendMessage(ctx, chatID, msgUserNotFound, nil)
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
		_, err := a.bot.SendMessage(ctx, chatID, msgTokenCreationFailed, nil)
		return err
	}

	if err := a.store.FixTokenOwner(ctx, user.ID, token); err != nil {
		return err
	}
	if _, err := a.store.SaveToken(ctx, user.ID, token); err != nil {
		return err
	}

	_, err = a.bot.SendMessage(ctx, chatID, msgSubscribed(username), &SendMessageExtra{ParseMode: "Markdown"})
	return err
}

func (a *App) getHelp(c *Context) error {
	commands, err := c.Bot.GetMyCommands(c.Ctx)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, cmd := range commands {
		fmt.Fprintf(&b, "/%s — %s\n", cmd.Command, cmd.Description)
	}
	_, err = c.Reply(b.String(), nil)
	return err
}

func parseMatchInt(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func (a *App) registerHandlers() {
	bot := a.bot

	bot.OnError(func(c *Context, orig error) {
		slog.Error("response handler failed", "error", orig)
		if _, err := c.Reply(msgRequestFailed, nil); err != nil {
			slog.Error("could not send error notification", "error", err)
		}
	})

	bot.Help(a.getHelp)
	bot.Start(a.getHelp)

	bot.Action(`deleteComment (\d+)`, func(c *Context) error {
		if err := c.AnswerCbQuery(); err != nil {
			return err
		}
		commentID := parseMatchInt(c.Match[1])
		if commentID == 0 {
			return fmt.Errorf("comment id not set")
		}
		comment, found, err := a.store.FindComment(c.Ctx, commentID)
		if err != nil {
			return err
		}
		if !found {
			_, err := c.Reply(msgCommentNotFound, nil)
			return err
		}
		if err := a.gitea.DeleteComment(c.Ctx, comment.Token, comment.Slug, comment.CommentID); err != nil {
			return err
		}
		_, err = c.EditMessageText(msgCommentDeleted, nil)
		return err
	})

	bot.Action(`stopIssue (\d+) (\d+)`, func(c *Context) error {
		if err := c.AnswerCbQuery(); err != nil {
			return err
		}
		userID := parseMatchInt(c.Match[1])
		issueID := parseMatchInt(c.Match[2])

		issue, found, err := a.store.FindIssue(c.Ctx, issueID)
		if err != nil {
			return err
		}
		if !found {
			_, err := c.Reply(msgIssueNotFound, nil)
			return err
		}
		user, found, err := a.store.GetUser(c.Ctx, userID)
		if err != nil {
			return err
		}
		if !found || user.TokenStr() == "" {
			_, err := c.Reply(msgUserNotFound, nil)
			return err
		}
		if err := a.gitea.StopStopwatch(c.Ctx, user.TokenStr(), issue.OwnerName, issue.Project, issue.Index); err != nil {
			slog.Error("could not stop stopwatch", "error", err)
			_, err := c.Reply(msgStopwatchStopFailed, nil)
			return err
		}
		_, err = c.Reply(msgStopwatchStopped(issue.Name), &SendMessageExtra{
			ReplyMarkup: inlineKeyboard([][]InlineKeyboardButton{
				{callbackButton(msgBeginIssue, fmt.Sprintf("startIssue %d %d", userID, issueID))},
			}),
		})
		return err
	})

	bot.Action(`startIssue (\d+) (\d+)`, func(c *Context) error {
		if err := c.AnswerCbQuery(); err != nil {
			return err
		}
		userID := parseMatchInt(c.Match[1])
		issueID := parseMatchInt(c.Match[2])

		issue, found, err := a.store.FindIssue(c.Ctx, issueID)
		if err != nil {
			return err
		}
		if !found {
			_, err := c.Reply(msgIssueNotFound, nil)
			return err
		}
		user, found, err := a.store.GetUser(c.Ctx, userID)
		if err != nil {
			return err
		}
		if !found || user.TokenStr() == "" {
			_, err := c.Reply(msgUserNotFound, nil)
			return err
		}
		if err := a.gitea.StartStopwatch(c.Ctx, user.TokenStr(), issue.OwnerName, issue.Project, issue.Index); err != nil {
			slog.Error("could not start stopwatch", "error", err)
			_, err := c.Reply(msgStopwatchStartFailed, nil)
			return err
		}
		_, err = c.Reply(msgStopwatchStarted(issue.Name), &SendMessageExtra{
			ReplyMarkup: inlineKeyboard([][]InlineKeyboardButton{
				{callbackButton(msgStopIssue, fmt.Sprintf("stopIssue %d %d", userID, issueID))},
			}),
		})
		return err
	})

	bot.Action(`unsubIssue (\d+) (\d+)`, func(c *Context) error {
		if err := c.AnswerCbQuery(); err != nil {
			return err
		}
		userID := parseMatchInt(c.Match[1])
		issueID := parseMatchInt(c.Match[2])

		issue, found, err := a.store.FindIssue(c.Ctx, issueID)
		if err != nil {
			return err
		}
		if !found {
			_, err := c.Reply(msgIssueNotFound, nil)
			return err
		}

		replySuccess := func() error {
			_, err := c.Reply(msgIssueUnsubbed(issue.Name), nil)
			return err
		}

		user, userFound, userErr := a.store.GetUser(c.Ctx, userID)
		if userErr == nil && userFound && user.TokenStr() != "" {
			if err := a.gitea.UnsubIssue(c.Ctx, user.TokenStr(), issue.OwnerName, issue.Project, issue.Index, user.Name); err != nil {
				slog.Error("could not unsub from issue through api", "error", err)
			} else {
				return replySuccess()
			}
		} else if userErr != nil {
			slog.Error("could not unsub from issue through api", "error", userErr)
		}

		ok, err := a.store.UnsubFromIssue(c.Ctx, userID, issueID)
		if err != nil {
			return err
		}
		if ok {
			return replySuccess()
		}
		_, err = c.Reply(msgUnsubFailed, nil)
		return err
	})

	bot.Command("unsubscribe", func(c *Context) error {
		users, err := a.store.FindSubscriptions(c.Ctx, c.Chat.ID)
		if err != nil {
			return err
		}
		if len(users) == 0 {
			_, err := c.Reply(msgNoUsersToUnsub, nil)
			return err
		}
		buttons := make([][]InlineKeyboardButton, len(users))
		for i, u := range users {
			buttons[i] = []InlineKeyboardButton{callbackButton(u.UserName, fmt.Sprintf("unsubUser %d", u.UserID))}
		}
		_, err = c.Reply(msgChooseUserToUnsub, &SendMessageExtra{ReplyMarkup: inlineKeyboard(buttons)})
		return err
	})

	bot.Action(`unsubUser (\d+)`, func(c *Context) error {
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
			_, err := c.Reply(msgUnsubSuccess, nil)
			return err
		}
		_, err = c.Reply(msgUnsubNotFound, nil)
		return err
	})

	bot.Command("subscribe", func(c *Context) error {
		_, err := c.Reply(msgLoginOauth(c.Chat.ID, a.cfg.OAuthStartURL), &SendMessageExtra{
			LinkPreviewOptions: &LinkPreviewOptions{IsDisabled: boolPtr(true)},
			ParseMode:          "Markdown",
		})
		return err
	})

	bot.Action(`toggle (\d+) (\w+)`, func(c *Context) error {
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
		case "notify_always":
			result, err := a.store.ToggleSetting(c.Ctx, chatID, userID, "notify_always")
			if err != nil {
				return err
			}
			if result == nil {
				_, err := c.Reply(msgSettingToggleFailed, nil)
				return err
			}
			if *result {
				_, err := c.Reply(msgTimeOffNotificationsEnabled, nil)
				return err
			}
			_, err = c.Reply(msgTimeOffNotificationsDisabled, nil)
			return err
		default:
			_, err := c.Reply(msgUnknownSetting, nil)
			return err
		}
	})

	bot.Action(`settings-user (\d+)`, func(c *Context) error {
		if err := c.AnswerCbQuery(); err != nil {
			return err
		}
		userID := parseMatchInt(c.Match[1])
		if userID == 0 {
			return fmt.Errorf("user id not set")
		}
		return a.subscriptionSettings(c, userID)
	})

	bot.Command("settings", func(c *Context) error {
		subs, err := a.store.FindSubscriptions(c.Ctx, c.Chat.ID)
		if err != nil {
			return err
		}
		if len(subs) == 0 {
			_, err := c.Reply(msgNoSubscriptions, nil)
			return err
		}
		if len(subs) == 1 {
			return a.subscriptionSettings(c, subs[0].UserID)
		}
		keys := make([][]InlineKeyboardButton, len(subs))
		for i, sub := range subs {
			keys[i] = []InlineKeyboardButton{callbackButton("@"+sub.UserName, fmt.Sprintf("settings-user %d", sub.UserID))}
		}
		_, err = c.Reply(msgChooseSubscription, &SendMessageExtra{ReplyMarkup: inlineKeyboard(keys)})
		return err
	})

	bot.OnEditedMessage(func(c *Context) error {
		edited := c.Update.EditedMessage
		editedMsgID := edited.MessageID
		if editedMsgID == 0 {
			_, err := c.Reply(msgRequestFailed, nil)
			return err
		}
		comment := strings.TrimSpace(derefStr(edited.Text))
		if comment == "" {
			_, err := c.Reply(msgEmptyComment, nil)
			return err
		}
		info, found, err := a.store.GetEditCommentInfo(c.Ctx, editedMsgID)
		if err != nil {
			return err
		}
		if !found {
			_, err := c.Reply(msgRequiredInfoNotFound, nil)
			return err
		}
		resp, err := a.gitea.EditComment(c.Ctx, info.Token, info.Slug, info.CommentID, comment)
		if err != nil {
			return err
		}
		if resp.HTMLURL == "" {
			_, err := c.Reply(msgRequestFailed, nil)
			return err
		}
		_, err = c.Reply(msgCommentEdited(resp.HTMLURL), &SendMessageExtra{
			LinkPreviewOptions: &LinkPreviewOptions{IsDisabled: boolPtr(true)},
			ParseMode:          "Markdown",
			ReplyParameters:    &ReplyParameters{MessageID: editedMsgID, AllowSendingWithoutReply: boolPtr(true)},
		})
		return err
	})

	bot.OnText(func(c *Context) error {
		var origMsgID int64
		if c.Message.ReplyToMessage != nil {
			origMsgID = c.Message.ReplyToMessage.MessageID
		}
		if origMsgID == 0 {
			_, err := c.Reply(msgNotFound, nil)
			return err
		}
		comment := strings.TrimSpace(derefStr(c.Message.Text))
		if comment == "" {
			_, err := c.Reply(msgEmptyComment, nil)
			return err
		}
		issue, found, err := a.store.GetIssueForComment(c.Ctx, origMsgID)
		if err != nil {
			return err
		}
		if !found {
			_, err := c.Reply(msgCommentRequirementsNotFound, nil)
			return err
		}
		resp, err := a.gitea.PostComment(c.Ctx, issue.Token, issue.Slug, issue.IssueIndex, comment)
		if err != nil {
			return err
		}
		if resp.HTMLURL == "" {
			issueURL := fmt.Sprintf("%s%s/issues/%d", a.cfg.GiteaURL, issue.Slug, issue.IssueIndex)
			_, err := c.ReplyWithMarkdown(msgCommentUnexpectedResponse(issueURL))
			return err
		}

		extra := &EditMessageTextExtra{
			LinkPreviewOptions: &LinkPreviewOptions{IsDisabled: boolPtr(true)},
			ParseMode:          "Markdown",
			ReplyMarkup: inlineKeyboard([][]InlineKeyboardButton{
				{callbackButton(msgDeleteComment, fmt.Sprintf("deleteComment %d", resp.ID))},
			}),
		}
		reply, err := c.Reply(msgCommentSaved(resp.HTMLURL, nil), &SendMessageExtra{
			LinkPreviewOptions: extra.LinkPreviewOptions,
			ParseMode:          extra.ParseMode,
			ReplyMarkup:        extra.ReplyMarkup,
			ReplyParameters:    &ReplyParameters{MessageID: c.Message.MessageID, AllowSendingWithoutReply: boolPtr(true)},
		})
		if err != nil {
			return err
		}

		if _, err := a.store.SaveComment(c.Ctx, c.Message.MessageID, origMsgID, resp.ID); err != nil {
			return err
		}

		// Gitea does not create comment notifications synchronously
		// with the request that posted the comment; instead a queued
		// job creates them with some delay in background workers. So
		// after posting we poll for the new notifications. A longer
		// wait is pointless: if none appeared within five seconds,
		// extra polling only loads the database.
		for i := 0; i < 5; i++ {
			if err := sleepCtx(c.Ctx, time.Second); err != nil {
				return err
			}
			receivers, err := a.store.GetCommentReceivers(c.Ctx, resp.ID)
			if err != nil {
				return err
			}
			if len(receivers) > 0 {
				nicks := make([]string, len(receivers))
				for j, r := range receivers {
					nicks[j] = r.UserName
				}
				_, err := c.Bot.EditMessageText(c.Ctx, reply.Chat.ID, reply.MessageID, msgCommentSaved(resp.HTMLURL, nicks), extra)
				return err
			}
		}
		slog.Info("could not find notifications for comment", "comment_id", resp.ID)
		return nil
	})
}

func (a *App) subscriptionSettings(c *Context, userID int64) error {
	user, found, err := a.store.GetUser(c.Ctx, userID)
	if err != nil {
		return err
	}
	if !found {
		_, err := c.Reply(msgUserNotFound, nil)
		return err
	}
	_, err = c.Reply(msgUserSettings(user.Name), &SendMessageExtra{
		ReplyMarkup: inlineKeyboard([][]InlineKeyboardButton{
			{callbackButton(msgTimeOffNotifications, fmt.Sprintf("toggle %d notify_always", userID))},
		}),
	})
	return err
}
