import { pool } from "./pool";

const sqlUnsub = `
    DELETE
    FROM telegram.subscription
    WHERE chat_id = $1
`;

export async function unsubscribeUserByChat(chatId: number) {
  const res = await pool.query(sqlUnsub, [chatId]);
  return res.rowCount === 1;
}
