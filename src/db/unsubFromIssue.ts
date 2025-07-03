import { pool } from "./pool";

const sqlUnsubIssue = `
    INSERT INTO issue_watch(user_id, issue_id, is_watching, created_unix, updated_unix)
    VALUES ($1, $2, FALSE, EXTRACT(EPOCH FROM NOW()), EXTRACT(EPOCH FROM NOW()))
    ON CONFLICT (user_id, issue_id) DO UPDATE SET is_watching  = excluded.is_watching,
                                                  created_unix = excluded.created_unix,
                                                  updated_unix = excluded.updated_unix
`;

export async function unsubFromIssue(userId: number, issueId: number) {
  const { rowCount } = await pool.query(sqlUnsubIssue, [userId, issueId]);
  return rowCount === 1;
}
