package bot

import (
	"log/slog"

	"github.com/hg/gitea-telegram/internal/telegram"
)

func (a *Bot) stopIssue(c *telegram.Context) error {
	return a.changeStopwatch(c, false)
}

func (a *Bot) startIssue(c *telegram.Context) error {
	return a.changeStopwatch(c, true)
}

func (a *Bot) changeStopwatch(c *telegram.Context, start bool) error {
	messages := a.messages(c)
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
		_, err := c.Reply(messages.IssueNotFound, nil)
		return err
	}
	user, found, err := a.store.GetUser(c.Ctx, userID)
	if err != nil {
		return err
	}
	if !found || user.TokenStr() == "" {
		_, err := c.Reply(messages.UserNotFound, nil)
		return err
	}
	change := a.gitea.StopStopwatch
	failure, logMessage := messages.StopwatchStopFailed, "could not stop stopwatch"
	success := messages.StopwatchStopped
	nextLabel, nextAction := messages.BeginIssue, actionStartIssue
	if start {
		change = a.gitea.StartStopwatch
		failure, logMessage = messages.StopwatchStartFailed, "could not start stopwatch"
		success = messages.StopwatchStarted
		nextLabel, nextAction = messages.StopIssue, actionStopIssue
	}
	if err := change(c.Ctx, user.TokenStr(), issue.OwnerName, issue.Project, issue.Index); err != nil {
		slog.Error(logMessage, "error", err)
		_, err := c.Reply(failure, nil)
		return err
	}
	_, err = c.Reply(success(issue.Name), &telegram.SendMessageExtra{
		ReplyMarkup: inlineKeyboard([][]telegram.InlineKeyboardButton{
			{issueButton(nextLabel, nextAction, userID, issueID)},
		}),
	})
	return err
}

func (a *Bot) unsubscribeIssue(c *telegram.Context) error {
	messages := a.messages(c)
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
		_, err := c.Reply(messages.IssueNotFound, nil)
		return err
	}

	replySuccess := func() error {
		_, err := c.Reply(messages.IssueUnsubbed(issue.Name), nil)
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
	_, err = c.Reply(messages.UnsubFailed, nil)
	return err
}
