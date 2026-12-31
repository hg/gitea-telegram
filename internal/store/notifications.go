package store

import (
	"context"
	"fmt"
)

// CommentType values (subset used by the bot).
const (
	CommentTypeComment       = 0
	CommentTypeReopen        = 1
	CommentTypeClose         = 2
	CommentTypeAssignees     = 9
	CommentTypeCode          = 21
	CommentTypeReview        = 22
	CommentTypeReviewRequest = 27
	CommentTypeMergePull     = 28
	CommentTypeDismissReview = 32
)

const (
	NotificationUnread = 1
	NotificationRead   = 2
)

type Notification struct {
	ID               int64
	ReceiverID       int64
	ReceiverLanguage string
	RepoName         string
	ProjectID        int64
	IssueID          int64
	IssueIndex       int64
	IssueName        string
	IssueClosed      bool
	IsPull           bool
	AuthorName       *string
	CommentText      *string
	CommentType      *int32
	ChatIDs          []int64
}

func notificationsSQL(withAllowlist bool) string {
	filterReceiver := ""
	if withAllowlist {
		filterReceiver = `AND receiver.lower_name = ANY($2::text[])`
	}
	return fmt.Sprintf(`
    SELECT nt.id                       AS id,
           nt.user_id                  AS receiver_id,
           COALESCE(receiver.language, '') AS receiver_language,
           repository.owner_name
               || '/'
               || repository.name      AS repo_name,
           repository.id               AS project_id,
           issue.id                    AS issue_id,
           issue.index                 AS issue_index,
           issue.name                  AS issue_name,
           issue.is_closed             AS issue_closed,
           issue.is_pull               AS is_pull,
           author.name                 AS author_name,
           NULLIF(comment.content, '') AS comment_text,
           comment.type                AS comment_type,
           ARRAY_AGG(sub.chat_id)      AS chat_ids
    FROM notification nt
             JOIN "user" receiver ON receiver.id = nt.user_id
             JOIN telegram.subscription sub ON sub.user_id = nt.user_id
             JOIN repository ON repository.id = nt.repo_id
             JOIN issue ON issue.id = nt.issue_id
             LEFT JOIN comment ON comment.id = NULLIF(nt.comment_id, 0)
             LEFT JOIN "user" author ON author.id = comment.poster_id
    WHERE nt.status = %d
      %s
      AND (comment.id IS NULL OR
           comment.type IN (%s))
      AND nt.updated_unix >= EXTRACT(EPOCH FROM NOW() - INTERVAL '1w')
      AND (NOT $1 OR sub.notify_always)
    GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13
    ORDER BY 1
`, NotificationUnread, filterReceiver, "0,1,2,9,27,28,22,21,32")
}

func (s *Store) GetNotifications(ctx context.Context, silent bool) ([]Notification, error) {
	args := []any{silent}
	if s.allowed != nil {
		args = append(args, s.allowed)
	}
	rows, err := s.pool.Query(ctx, s.notificationQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Notification
	for rows.Next() {
		var n Notification
		var id, receiverID, projectID, issueID, issueIndex int32
		if err := rows.Scan(&id, &receiverID, &n.ReceiverLanguage, &n.RepoName, &projectID, &issueID, &issueIndex,
			&n.IssueName, &n.IssueClosed, &n.IsPull, &n.AuthorName, &n.CommentText, &n.CommentType, &n.ChatIDs); err != nil {
			return nil, err
		}
		n.ID = int64(id)
		n.ReceiverID = int64(receiverID)
		n.ProjectID = int64(projectID)
		n.IssueID = int64(issueID)
		n.IssueIndex = int64(issueIndex)
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

const sqlMarkNotificationRead = `
    UPDATE notification
    SET status = $2
    WHERE id = $1
`

func (s *Store) MarkNotificationRead(ctx context.Context, notificationID int64) (bool, error) {
	return s.execBool(ctx, sqlMarkNotificationRead, notificationID, NotificationRead)
}

const sqlSaveMessage = `
    INSERT INTO telegram.message(message_id, chat_id, notification_id)
    VALUES ($1, $2, $3)
`

func (s *Store) SaveMessage(ctx context.Context, messageID, chatID, notificationID int64) (bool, error) {
	return s.execBool(ctx, sqlSaveMessage, messageID, chatID, notificationID)
}
