import { pool } from "./pool";

export interface GetEditCommentInfoResult {
  readonly slug: string;
  readonly comment_id: number;
  readonly token: string;
}

const sqlGetEditCommentInfo = `
    SELECT repository.owner_name || '/' || repository.name AS slug,
           tgCom.comment_id,
           token.token
    FROM telegram.comment tgCom
             JOIN public.comment com ON com.id = tgCom.comment_id
             JOIN telegram.token ON token.user_id = com.poster_id
             JOIN issue ON issue.id = com.issue_id
             JOIN repository ON repository.id = issue.repo_id
    WHERE tgCom.comment_msg_id = $1
`;

export async function getEditCommentInfo(
  commentMsgId: number
): Promise<GetEditCommentInfoResult | undefined> {
  const { rows } = await pool.query<GetEditCommentInfoResult>(
    sqlGetEditCommentInfo,
    [commentMsgId]
  );
  return rows[0];
}
