package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type FindIssueResult struct {
	ID        int64
	OwnerName string
	Project   string
	Index     int64
	Name      string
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
