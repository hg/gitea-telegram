import { pool } from "./pool";

const sqlUnsubUser = `
    DELETE
    FROM telegram.subscription
    WHERE user_id = $1
      AND chat_id = $2
`;

export async function unsubscribeUser(userId: number, chatId: number) {
  const res = await pool.query(sqlUnsubUser, [userId, chatId]);
  return res.rowCount === 1;
}
