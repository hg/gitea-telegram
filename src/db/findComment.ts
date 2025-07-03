import { pool } from "./pool";

export interface FindCommentResult {
  readonly token: string;
  readonly slug: string;
  readonly comment_id: number;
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
`;

export async function findComment(
  commentId: number
): Promise<FindCommentResult | undefined> {
  const { rows } = await pool.query<FindCommentResult>(sqlFindComment, [
    commentId,
  ]);
  return rows[0];
}
