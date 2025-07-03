import { pool } from "./pool";

export interface CommentReceiversResult {
  readonly user_id: number;
  readonly user_name: string;
}

const sqlGetCommentReceivers = `
  SELECT nt.user_id,
         receiver.name as user_name
  FROM notification nt
           JOIN "user" receiver ON receiver.id = nt.user_id
  WHERE nt.comment_id = $1
`;

export async function getCommentReceivers(commentId: number) {
  const { rows } = await pool.query<CommentReceiversResult>(
    sqlGetCommentReceivers,
    [commentId]
  );
  return rows;
}
