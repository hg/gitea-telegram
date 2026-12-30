package main

// All database queries. Placeholders $1… match pgx natively.
// No transactions.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
	notificationUnread = 1
	notificationRead   = 2
)

type Notification struct {
	ID          int64
	ReceiverID  int64
	RepoName    string
	ProjectID   int64
	IssueID     int64
	IssueIndex  int64
	IssueName   string
	IssueClosed bool
	IsPull      bool
	AuthorName  *string
	CommentText *string
	CommentType *int32
	ChatIDs     []int64
}

type FindCommentResult struct {
	CommentID int64
	Token     string
	Slug      string
}

type FindIssueResult struct {
	ID        int64
	OwnerName string
	Project   string
	Index     int64
	Name      string
}

type Subscription struct {
	ChatID       int64
	UserID       int64
	NotifyAlways bool
	UserName     string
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

type UserResult struct {
	ID    int64
	Name  string
	Token *string
}

func (u *UserResult) TokenStr() string {
	if u == nil || u.Token == nil {
		return ""
	}
	return *u.Token
}

type Store struct {
	pool    *pgxpool.Pool
	allowed []string

	sqlNotificationsAllowed string
	sqlNotificationsAll     string
}

func NewStore(cfg *Config) (*Store, error) {
	poolCfg, err := pgxpool.ParseConfig("")
	if err != nil {
		return nil, err
	}
	poolCfg.ConnConfig.Host = cfg.DBHost
	poolCfg.ConnConfig.Port = uint16(cfg.DBPort)
	poolCfg.ConnConfig.User = cfg.DBUser
	poolCfg.ConnConfig.Password = cfg.DBPass
	poolCfg.ConnConfig.Database = cfg.DBName
	poolCfg.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(context.Background(), poolCfg)
	if err != nil {
		return nil, err
	}
	s := &Store{pool: pool, allowed: cfg.AllowedUsernames}
	s.sqlNotificationsAllowed = notificationsSQL(true)
	s.sqlNotificationsAll = notificationsSQL(false)
	return s, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func notificationsSQL(withAllowlist bool) string {
	joinReceiver := ""
	filterReceiver := ""
	if withAllowlist {
		joinReceiver = `JOIN "user" receiver ON receiver.id = nt.user_id`
		filterReceiver = `AND receiver.lower_name = ANY($2::text[])`
	}
	return fmt.Sprintf(`
    SELECT nt.id                       AS id,
           nt.user_id                  AS receiver_id,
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
             %s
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
    GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12
    ORDER BY 1
`, joinReceiver, notificationUnread, filterReceiver, "0,1,2,9,27,28,22,21,32")
}

func (s *Store) GetNotifications(ctx context.Context, silent bool) ([]Notification, error) {
	var rows pgx.Rows
	var err error
	if s.allowed != nil {
		rows, err = s.pool.Query(ctx, s.sqlNotificationsAllowed, silent, s.allowed)
	} else {
		rows, err = s.pool.Query(ctx, s.sqlNotificationsAll, silent)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Notification
	for rows.Next() {
		var n Notification
		var id, receiverID, projectID, issueID, issueIndex int32
		if err := rows.Scan(&id, &receiverID, &n.RepoName, &projectID, &issueID, &issueIndex,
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

func (s *Store) execBool(ctx context.Context, sql string, args ...any) (bool, error) {
	tag, err := s.pool.Exec(ctx, sql, args...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

const sqlAddSubscription = `
    INSERT INTO telegram.subscription(user_id, chat_id)
    VALUES ($1, $2)
    ON CONFLICT (user_id, chat_id) DO NOTHING
`

func (s *Store) AddSubscription(ctx context.Context, userID, chatID int64) (bool, error) {
	return s.execBool(ctx, sqlAddSubscription, userID, chatID)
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

const sqlFindIssue = `
    SELECT issue.id,
           issue.name,
           issue.index,
           repository.owner_name,
           repository.name AS project
    FROM issue
             JOIN repository ON repository.id = issue.repo_id
    WHERE issue.id = $1
`

func (s *Store) FindIssue(ctx context.Context, issueID int64) (*FindIssueResult, bool, error) {
	var r FindIssueResult
	var idx int32
	err := s.pool.QueryRow(ctx, sqlFindIssue, issueID).Scan(&r.ID, &r.Name, &idx, &r.OwnerName, &r.Project)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	r.Index = int64(idx)
	return &r, true, nil
}

const sqlFindSubscriptions = `
    SELECT sub.chat_id,
           sub.user_id,
           sub.notify_always,
           usr.name AS user_name
    FROM telegram.subscription sub
             JOIN "user" usr ON usr.id = sub.user_id
    WHERE sub.chat_id = $1
`

func (s *Store) FindSubscriptions(ctx context.Context, chatID int64) ([]Subscription, error) {
	rows, err := s.pool.Query(ctx, sqlFindSubscriptions, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subscription
	for rows.Next() {
		var r Subscription
		if err := rows.Scan(&r.ChatID, &r.UserID, &r.NotifyAlways, &r.UserName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const sqlFixTokenOwner = `
    UPDATE access_token
    SET uid = $1
    WHERE $2 LIKE '%' || token_last_eight
`

func (s *Store) FixTokenOwner(ctx context.Context, userID int64, token string) error {
	_, err := s.pool.Exec(ctx, sqlFixTokenOwner, userID, token)
	return err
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

const sqlGetUser = `
    SELECT usr.id,
           usr.name,
           token.token
    FROM "user" usr
             LEFT JOIN telegram.token ON token.user_id = usr.id
    WHERE usr.id = $1
`

func (s *Store) GetUser(ctx context.Context, userID int64) (*UserResult, bool, error) {
	var r UserResult
	err := s.pool.QueryRow(ctx, sqlGetUser, userID).Scan(&r.ID, &r.Name, &r.Token)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &r, true, nil
}

const sqlMarkNotificationRead = `
    UPDATE notification
    SET status = 2
    WHERE id = $1
`

func (s *Store) MarkNotificationRead(ctx context.Context, notificationID int64) (bool, error) {
	return s.execBool(ctx, sqlMarkNotificationRead, notificationID)
}

const sqlSaveComment = `
    INSERT INTO telegram.comment(comment_msg_id, original_msg_id, comment_id)
    VALUES ($1, $2, $3)
`

func (s *Store) SaveComment(ctx context.Context, commentMsgID, origMsgID, commentID int64) (bool, error) {
	return s.execBool(ctx, sqlSaveComment, commentMsgID, origMsgID, commentID)
}

const sqlSaveMessage = `
    INSERT INTO telegram.message(message_id, chat_id, notification_id)
    VALUES ($1, $2, $3)
`

func (s *Store) SaveMessage(ctx context.Context, messageID, chatID, notificationID int64) (bool, error) {
	return s.execBool(ctx, sqlSaveMessage, messageID, chatID, notificationID)
}

const sqlSaveToken = `
    INSERT INTO telegram.token(user_id, token)
    VALUES ($1, $2)
    ON CONFLICT(user_id) DO UPDATE SET token = EXCLUDED.token
`

func (s *Store) SaveToken(ctx context.Context, userID int64, token string) (bool, error) {
	return s.execBool(ctx, sqlSaveToken, userID, token)
}

var settingColumns = map[string]string{
	"notify_always": "notify_always",
}

// ToggleSetting flips an allowlisted subscription column and
// returns its new value, or nil when no subscription row matched.
func (s *Store) ToggleSetting(ctx context.Context, chatID, userID int64, setting string) (*bool, error) {
	column, ok := settingColumns[setting]
	if !ok {
		return nil, fmt.Errorf("unknown setting column: %s", setting)
	}
	sql := fmt.Sprintf(`
      UPDATE telegram.subscription
      SET %s = NOT %s
      WHERE chat_id = $1
        AND user_id = $2
      RETURNING %s
  `, column, column, column)
	var v bool
	err := s.pool.QueryRow(ctx, sql, chatID, userID).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

const sqlUnsubIssue = `
    INSERT INTO issue_watch(user_id, issue_id, is_watching, created_unix, updated_unix)
    VALUES ($1, $2, FALSE, EXTRACT(EPOCH FROM NOW()), EXTRACT(EPOCH FROM NOW()))
    ON CONFLICT (user_id, issue_id) DO UPDATE SET is_watching  = excluded.is_watching,
                                                  created_unix = excluded.created_unix,
                                                  updated_unix = excluded.updated_unix
`

func (s *Store) UnsubFromIssue(ctx context.Context, userID, issueID int64) (bool, error) {
	return s.execBool(ctx, sqlUnsubIssue, userID, issueID)
}

const sqlUnsubUserByChat = `
    DELETE
    FROM telegram.subscription
    WHERE chat_id = $1
`

func (s *Store) UnsubscribeUserByChat(ctx context.Context, chatID int64) (bool, error) {
	return s.execBool(ctx, sqlUnsubUserByChat, chatID)
}

const sqlUnsubUser = `
    DELETE
    FROM telegram.subscription
    WHERE user_id = $1
      AND chat_id = $2
`

func (s *Store) UnsubscribeUser(ctx context.Context, userID, chatID int64) (bool, error) {
	return s.execBool(ctx, sqlUnsubUser, userID, chatID)
}
