package main

import (
	"fmt"
	"log/slog"

	"github.com/hg/gitea-telegram/internal/telegram"
)

func (a *App) stopIssue(c *telegram.Context) error {
	return a.changeStopwatch(c, false)
}

func (a *App) startIssue(c *telegram.Context) error {
	return a.changeStopwatch(c, true)
}

func (a *App) changeStopwatch(c *telegram.Context, start bool) error {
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
		_, err := c.Reply(a.cfg.Messages.issueNotFound, nil)
		return err
	}
	user, found, err := a.store.GetUser(c.Ctx, userID)
	if err != nil {
		return err
	}
	if !found || user.TokenStr() == "" {
		_, err := c.Reply(a.cfg.Messages.userNotFound, nil)
		return err
	}
	change := a.gitea.StopStopwatch
	failure, logMessage := a.cfg.Messages.stopwatchStopFailed, "could not stop stopwatch"
	success := a.cfg.Messages.stopwatchStoppedFormat
	nextLabel, nextAction := a.cfg.Messages.beginIssue, actionStartIssue
	if start {
		change = a.gitea.StartStopwatch
		failure, logMessage = a.cfg.Messages.stopwatchStartFailed, "could not start stopwatch"
		success = a.cfg.Messages.stopwatchStartedFormat
		nextLabel, nextAction = a.cfg.Messages.stopIssue, actionStopIssue
	}
	if err := change(c.Ctx, user.TokenStr(), issue.OwnerName, issue.Project, issue.Index); err != nil {
		slog.Error(logMessage, "error", err)
		_, err := c.Reply(failure, nil)
		return err
	}
	_, err = c.Reply(fmt.Sprintf(success, issue.Name), &telegram.SendMessageExtra{
		ReplyMarkup: inlineKeyboard([][]telegram.InlineKeyboardButton{
			{issueButton(nextLabel, nextAction, userID, issueID)},
		}),
	})
	return err
}

func (a *App) unsubscribeIssue(c *telegram.Context) error {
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
		_, err := c.Reply(a.cfg.Messages.issueNotFound, nil)
		return err
	}

	replySuccess := func() error {
		_, err := c.Reply(fmt.Sprintf(a.cfg.Messages.issueUnsubbedFormat, issue.Name), nil)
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
	_, err = c.Reply(a.cfg.Messages.unsubFailed, nil)
	return err
}
