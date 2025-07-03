import { pool } from "./pool";

const sqlSaveMessage = `
    INSERT INTO telegram.message(message_id, chat_id, notification_id)
    VALUES ($1, $2, $3)
`;

export async function saveMessage(
  messageId: number,
  chatId: number,
  notificationId: number
) {
  const res = await pool.query(sqlSaveMessage, [
    messageId,
    chatId,
    notificationId,
  ]);
  return res.rowCount === 1;
}
