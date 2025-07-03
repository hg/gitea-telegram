import { pool } from "./pool";

export interface IssueForCommentResult {
  readonly token: string;
  readonly slug: string;
  readonly issue_index: number;
}

const sqlGetMessageForComment = `
    SELECT token.token,
           repo.owner_name || '/' || repo.name AS slug,
           issue.index                            issue_index
    FROM telegram.message
             JOIN notification ON notification.id = message.notification_id
             JOIN telegram.token ON token.user_id = notification.user_id
             JOIN issue ON issue.id = notification.issue_id
             JOIN repository repo ON repo.id = issue.repo_id
    WHERE message.message_id = $1
`;

export async function getIssueForComment(
  originalMessageId: number
): Promise<IssueForCommentResult | undefined> {
  const res = await pool.query<IssueForCommentResult>(sqlGetMessageForComment, [
    originalMessageId,
  ]);
  return res.rows[0];
}
