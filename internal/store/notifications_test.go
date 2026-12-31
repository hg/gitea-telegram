package store_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/hg/gitea-telegram/internal/store"
	"github.com/hg/gitea-telegram/internal/testkit"
)

func TestMain(m *testing.M) { testkit.RunPostgresTests(m) }

func TestGetNotifications(t *testing.T) {
	t.Parallel()
	pool, _ := testkit.NewDB(t, "../../schema.sql")
	allowed := store.New(pool, []string{"alice"})
	testkit.SeedBasic(t, pool)
	testkit.Exec(t, pool, `UPDATE public."user" SET name = 'Alice', language = 'en-US' WHERE id = 1`)
	testkit.Exec(t, pool, `INSERT INTO public.comment(id, issue_id, poster_id, content, type) VALUES
		(1000, 101, 2, 'please review', 21),
		(1001, 100, 2, '', 1),
		(1002, 100, 2, 'pushed commits', 29)`)
	testkit.Exec(t, pool, `INSERT INTO telegram.subscription(user_id, chat_id, notify_always) VALUES
		(1, 100, TRUE), (1, 101, FALSE), (2, 200, FALSE)`)
	// 5: already read; 6: too old; 7: PR push; 8: no subscription.
	testkit.Exec(t, pool, `
		WITH ts AS (SELECT EXTRACT(EPOCH FROM NOW())::bigint AS now)
		INSERT INTO public.notification(id, user_id, repo_id, issue_id, comment_id, status, updated_unix)
		SELECT v.id, v.user_id, 10, v.issue_id, v.comment_id, v.status, ts.now - v.age
		FROM ts, (VALUES
			(1, 1, 101, 1000, 1, 0),
			(2, 2, 100, 1001, 1, 0),
			(3, 1, 100, NULL, 1, 0),
			(4, 1, 100, 0,    1, 0),
			(5, 1, 101, 1000, 2, 0),
			(6, 1, 101, 1000, 1, 864000),
			(7, 1, 100, 1002, 1, 0),
			(8, 249, 100, NULL, 1, 0)
		) AS v(id, user_id, issue_id, comment_id, status, age)`)

	unrestricted := store.New(pool, nil)

	for _, tc := range []struct {
		name   string
		store  *store.Store
		silent bool
		want   map[int64][]int64
	}{
		{"allowlist uses receiver's lowercase name", allowed, false, map[int64][]int64{1: {100, 101}, 3: {100, 101}, 4: {100, 101}}},
		{"unrestricted includes other subscribed users", unrestricted, false, map[int64][]int64{1: {100, 101}, 2: {200}, 3: {100, 101}, 4: {100, 101}}},
		{"off hours only includes notify-always chats", unrestricted, true, map[int64][]int64{1: {100}, 3: {100}, 4: {100}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := tc.store.GetNotifications(t.Context(), tc.silent)
			if err != nil {
				t.Fatal(err)
			}
			chats := make(map[int64][]int64)
			for _, n := range rows {
				slices.Sort(n.ChatIDs)
				chats[n.ID] = n.ChatIDs
				switch n.ID {
				case 1:
					if n.ReceiverID != 1 || n.ReceiverLanguage != "en-US" || !n.IsPull || n.RepoName != "acme/widgets" || n.IssueIndex != 8 ||
						(n.AuthorName == nil || *n.AuthorName != "bob") || (n.CommentText == nil || *n.CommentText != "please review") ||
						n.CommentType == nil || *n.CommentType != store.CommentTypeCode {
						t.Errorf("code notification = %+v", n)
					}
				case 2:
					if n.ReceiverLanguage != "" || n.CommentText != nil || n.CommentType == nil || *n.CommentType != store.CommentTypeReopen {
						t.Errorf("empty reopen comment = %+v", n)
					}
				case 3, 4:
					if n.AuthorName != nil || n.CommentText != nil || n.CommentType != nil {
						t.Errorf("notification without a comment = %+v", n)
					}
				}
			}
			if len(rows) != len(tc.want) || !maps.EqualFunc(chats, tc.want, slices.Equal[[]int64]) {
				t.Errorf("notifications by ID = %v, want %v", chats, tc.want)
			}
		})
	}
}
