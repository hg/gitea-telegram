import { pool } from "./pool";

export interface FindSubscriptionsResult {
  readonly chat_id: number;
  readonly user_id: number;
  readonly notify_always: boolean;
  readonly user_name: string;
}

const sql = `
    SELECT sub.chat_id,
           sub.user_id,
           sub.notify_always,
           usr.name AS user_name
    FROM telegram.subscription sub
             JOIN "user" usr ON usr.id = sub.user_id
    WHERE sub.chat_id = $1
`;

export async function findSubscriptions(chatId: number) {
  const { rows } = await pool.query<FindSubscriptionsResult>(sql, [chatId]);
  return rows;
}
