import { pool } from "./pool";

const sqlSaveComment = `
    INSERT INTO telegram.comment(comment_msg_id, original_msg_id, comment_id)
    VALUES ($1, $2, $3)
`;

export async function saveComment(
  commentMsgId: number,
  origMsgId: number,
  commentId: number
) {
  const { rowCount } = await pool.query(sqlSaveComment, [
    commentMsgId,
    origMsgId,
    commentId,
  ]);
  return rowCount === 1;
}
