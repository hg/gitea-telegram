import { pool } from "./pool";

const sqlAddSubscription = `
    INSERT INTO telegram.subscription(user_id, chat_id)
    VALUES ($1, $2)
    ON CONFLICT (user_id, chat_id) DO NOTHING
`;

export async function addSubscription(userId: number, chatId: number) {
  const { rowCount } = await pool.query(sqlAddSubscription, [userId, chatId]);
  return rowCount === 1;
}
