package main

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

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

func (s *Store) execBool(ctx context.Context, sql string, args ...any) (bool, error) {
	tag, err := s.pool.Exec(ctx, sql, args...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
