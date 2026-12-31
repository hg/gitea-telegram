// Package store persists bot state and reads Gitea notifications in Postgres.
package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool              *pgxpool.Pool
	allowed           []string
	notificationQuery string
}

// New uses the caller's pool and selects the notification query for its allowlist.
func New(pool *pgxpool.Pool, allowed []string) *Store {
	return &Store{
		pool:              pool,
		allowed:           allowed,
		notificationQuery: notificationsSQL(allowed != nil),
	}
}

func (s *Store) execBool(ctx context.Context, sql string, args ...any) (bool, error) {
	tag, err := s.pool.Exec(ctx, sql, args...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
