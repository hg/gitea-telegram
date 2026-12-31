package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type FindCommentResult struct {
	CommentID int64
	Token     string
	Slug      string
}

type CommentReceiver struct {
	UserID   int64
	UserName string
}

type EditCommentInfo struct {
	Slug      string
	CommentID int64
	Token     string
}

type IssueForComment struct {
	Token      string
	Slug       string
	IssueIndex int64
}

const sqlFindComment = `
    SELECT comment.id      AS comment_id,
           token.token     AS token,
           repository.owner_name ||
           '/' ||
           repository.name AS slug
    FROM comment
             JOIN telegram.token ON token.user_id = comment.poster_id
             JOIN issue ON issue.id = comment.issue_id
             JOIN repository ON repository.id = issue.repo_id
    WHERE comment.id = $1
`

func (s *Store) FindComment(ctx context.Context, commentID int64) (*FindCommentResult, bool, error) {
	var r FindCommentResult
	err := s.pool.QueryRow(ctx, sqlFindComment, commentID).Scan(&r.CommentID, &r.Token, &r.Slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &r, true, nil
}

const sqlGetCommentReceivers = `
  SELECT nt.user_id,
         receiver.name as user_name
  FROM notification nt
           JOIN "user" receiver ON receiver.id = nt.user_id
  WHERE nt.comment_id = $1
`

func (s *Store) GetCommentReceivers(ctx context.Context, commentID int64) ([]CommentReceiver, error) {
	rows, err := s.pool.Query(ctx, sqlGetCommentReceivers, commentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommentReceiver
	for rows.Next() {
		var r CommentReceiver
		if err := rows.Scan(&r.UserID, &r.UserName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const sqlGetEditCommentInfo = `
    SELECT repository.owner_name || '/' || repository.name AS slug,
           tgCom.comment_id,
           token.token
    FROM telegram.comment tgCom
             JOIN public.comment com ON com.id = tgCom.comment_id
             JOIN telegram.token ON token.user_id = com.poster_id
             JOIN issue ON issue.id = com.issue_id
             JOIN repository ON repository.id = issue.repo_id
    WHERE tgCom.comment_msg_id = $1
`

func (s *Store) GetEditCommentInfo(ctx context.Context, commentMsgID int64) (*EditCommentInfo, bool, error) {
	var r EditCommentInfo
	err := s.pool.QueryRow(ctx, sqlGetEditCommentInfo, commentMsgID).Scan(&r.Slug, &r.CommentID, &r.Token)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &r, true, nil
}

const sqlGetIssueForComment = `
    SELECT token.token,
           repo.owner_name || '/' || repo.name AS slug,
           issue.index                            issue_index
    FROM telegram.message
             JOIN notification ON notification.id = message.notification_id
             JOIN telegram.token ON token.user_id = notification.user_id
             JOIN issue ON issue.id = notification.issue_id
             JOIN repository repo ON repo.id = issue.repo_id
    WHERE message.message_id = $1
`

func (s *Store) GetIssueForComment(ctx context.Context, originalMessageID int64) (*IssueForComment, bool, error) {
	var r IssueForComment
	var idx int32
	err := s.pool.QueryRow(ctx, sqlGetIssueForComment, originalMessageID).Scan(&r.Token, &r.Slug, &idx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	r.IssueIndex = int64(idx)
	return &r, true, nil
}

const sqlSaveComment = `
    INSERT INTO telegram.comment(comment_msg_id, original_msg_id, comment_id)
    VALUES ($1, $2, $3)
`

func (s *Store) SaveComment(ctx context.Context, commentMsgID, origMsgID, commentID int64) (bool, error) {
	return s.execBool(ctx, sqlSaveComment, commentMsgID, origMsgID, commentID)
}
