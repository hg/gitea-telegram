import { pool } from "./pool";
import { CommentType, NotificationStatus } from "./types";
import { allowedGiteaUsernames } from "../consts";

export type UsedCommentTypes =
  | CommentType.Comment
  | CommentType.Reopen
  | CommentType.Close
  | CommentType.Assignees
  | CommentType.ReviewRequest
  | CommentType.DismissReview
  | CommentType.Review
  | CommentType.Code
  | CommentType.MergePull;

export interface FindNotificationsResult {
  readonly id: number;
  readonly receiver_id: number;
  readonly repo_name: string;
  readonly project_id: number;
  readonly issue_id: number;
  readonly issue_index: number;
  readonly issue_name: string;
  readonly issue_closed: boolean;
  readonly is_pull: boolean;
  readonly author_name: string;
  readonly comment_text: string;
  readonly chat_ids: number[];
  readonly comment_type: UsedCommentTypes;
}

// Зачем объект? Заставляем type checker проверить, что мы не
// забыли перечислить все значения из UsedCommentTypes.
const pickTypes: Record<UsedCommentTypes, unknown> = {
  [CommentType.Comment]: null,
  [CommentType.Reopen]: null,
  [CommentType.Close]: null,
  [CommentType.Assignees]: null,
  [CommentType.ReviewRequest]: null,
  [CommentType.DismissReview]: null,
  [CommentType.Review]: null,
  [CommentType.Code]: null,
  [CommentType.MergePull]: null,
};

const pickTypesIn = Object.keys(pickTypes).join(",");

const sql = `
    SELECT nt.id                       AS id,
           nt.user_id                  AS receiver_id,
           repository.owner_name
               || '/'
               || repository.name      AS repo_name,
           repository.id               AS project_id,
           issue.id                    AS issue_id,
           issue.index                 AS issue_index,
           issue.name                  AS issue_name,
           issue.is_closed             AS issue_closed,
           issue.is_pull               AS is_pull,
           author.name                 AS author_name,
           NULLIF(comment.content, '') AS comment_text,
           comment.type                AS comment_type,
           ARRAY_AGG(sub.chat_id)      AS chat_ids
    FROM notification nt
             ${allowedGiteaUsernames ? 'JOIN "user" receiver ON receiver.id = nt.user_id' : ""}
             JOIN telegram.subscription sub ON sub.user_id = nt.user_id
             JOIN repository ON repository.id = nt.repo_id
             JOIN issue ON issue.id = nt.issue_id
             LEFT JOIN comment ON comment.id = NULLIF(nt.comment_id, 0)
             LEFT JOIN "user" author ON author.id = comment.poster_id
    WHERE nt.status = ${NotificationStatus.Unread}
      ${allowedGiteaUsernames ? "AND receiver.lower_name = ANY($2::text[])" : ""}
      AND (comment.id IS NULL OR
           comment.type IN (${pickTypesIn}))
      AND nt.updated_unix >= EXTRACT(EPOCH FROM NOW() - INTERVAL '1w')
      AND (NOT $1 OR sub.notify_always)
    GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12
    ORDER BY 1
`;

export async function getNotifications(silent: boolean) {
  const params: unknown[] = [silent];
  if (allowedGiteaUsernames) {
    params.push([...allowedGiteaUsernames]);
  }
  const { rows } = await pool.query<FindNotificationsResult>(sql, params);
  return rows;
}
