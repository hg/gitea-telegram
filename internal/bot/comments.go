package bot

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/hg/gitea-telegram/internal/telegram"
)

func (a *Bot) deleteComment(c *telegram.Context) error {
	messages := a.messages(c)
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
		_, err := c.Reply(messages.CommentNotFound, nil)
		return err
	}
	if err := a.gitea.DeleteComment(c.Ctx, comment.Token, comment.Slug, comment.CommentID); err != nil {
		return err
	}
	_, err = c.EditMessageText(messages.CommentDeleted, nil)
	return err
}

func (a *Bot) editComment(c *telegram.Context) error {
	messages := a.messages(c)
	edited := c.Update.EditedMessage
	editedMsgID := edited.MessageID
	if editedMsgID == 0 {
		_, err := c.Reply(messages.RequestFailed, nil)
		return err
	}
	comment := strings.TrimSpace(derefStr(edited.Text))
	if comment == "" {
		_, err := c.Reply(messages.EmptyComment, nil)
		return err
	}
	info, found, err := a.store.GetEditCommentInfo(c.Ctx, editedMsgID)
	if err != nil {
		return err
	}
	if !found {
		_, err := c.Reply(messages.RequiredInfoNotFound, nil)
		return err
	}
	resp, err := a.gitea.EditComment(c.Ctx, info.Token, info.Slug, info.CommentID, comment)
	if err != nil {
		return err
	}
	if resp.HTMLURL == "" {
		_, err := c.Reply(messages.RequestFailed, nil)
		return err
	}
	_, err = c.Reply(messages.CommentEdited(resp.HTMLURL), &telegram.SendMessageExtra{
		LinkPreviewOptions: &telegram.LinkPreviewOptions{IsDisabled: boolPtr(true)},
		ParseMode:          "Markdown",
		ReplyParameters:    &telegram.ReplyParameters{MessageID: editedMsgID, AllowSendingWithoutReply: boolPtr(true)},
	})
	return err
}

func (a *Bot) postComment(c *telegram.Context) error {
	messages := a.messages(c)
	var origMsgID int64
	if c.Message.ReplyToMessage != nil {
		origMsgID = c.Message.ReplyToMessage.MessageID
	}
	if origMsgID == 0 {
		_, err := c.Reply(messages.NotFound, nil)
		return err
	}
	comment := strings.TrimSpace(derefStr(c.Message.Text))
	if comment == "" {
		_, err := c.Reply(messages.EmptyComment, nil)
		return err
	}
	issue, found, err := a.store.GetIssueForComment(c.Ctx, origMsgID)
	if err != nil {
		return err
	}
	if !found {
		_, err := c.Reply(messages.CommentRequirementsNotFound, nil)
		return err
	}
	resp, err := a.gitea.PostComment(c.Ctx, issue.Token, issue.Slug, issue.IssueIndex, comment)
	if err != nil {
		return err
	}
	if resp.HTMLURL == "" {
		issueURL := fmt.Sprintf("%s%s/issues/%d", a.cfg.GiteaURL, issue.Slug, issue.IssueIndex)
		_, err := c.ReplyWithMarkdown(messages.CommentUnexpectedResponse(issueURL))
		return err
	}

	extra := &telegram.EditMessageTextExtra{
		LinkPreviewOptions: &telegram.LinkPreviewOptions{IsDisabled: boolPtr(true)},
		ParseMode:          "Markdown",
		ReplyMarkup: inlineKeyboard([][]telegram.InlineKeyboardButton{
			{callbackButton(messages.DeleteComment, fmt.Sprintf("%s %d", actionDeleteComment, resp.ID))},
		}),
	}
	reply, err := c.Reply(messages.CommentSaved(resp.HTMLURL, nil), &telegram.SendMessageExtra{
		LinkPreviewOptions: extra.LinkPreviewOptions,
		ParseMode:          extra.ParseMode,
		ReplyMarkup:        extra.ReplyMarkup,
		ReplyParameters:    &telegram.ReplyParameters{MessageID: c.Message.MessageID, AllowSendingWithoutReply: boolPtr(true)},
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
			recipients := make([]string, len(receivers))
			for j, r := range receivers {
				recipients[j] = r.UserName
			}
			_, err := c.Bot.EditMessageText(c.Ctx, reply.Chat.ID, reply.MessageID, messages.CommentSaved(resp.HTMLURL, recipients), extra)
			return err
		}
	}
	slog.Info("could not find notifications for comment", "comment_id", resp.ID)
	return nil
}
