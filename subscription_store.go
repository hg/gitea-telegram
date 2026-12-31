package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type Subscription struct {
	ChatID       int64
	UserID       int64
	NotifyAlways bool
	UserName     string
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

const sqlAddSubscription = `
    INSERT INTO telegram.subscription(user_id, chat_id)
    VALUES ($1, $2)
    ON CONFLICT (user_id, chat_id) DO NOTHING
`

func (s *Store) AddSubscription(ctx context.Context, userID, chatID int64) (bool, error) {
	return s.execBool(ctx, sqlAddSubscription, userID, chatID)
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
