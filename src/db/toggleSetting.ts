import { ChatSetting } from "../settings";
import { pool } from "./pool";

const columns: Record<ChatSetting, string> = {
  notify_always: "notify_always",
};

export async function toggleSetting(
  chatId: number,
  userId: number,
  setting: ChatSetting,
): Promise<boolean | null> {
  const column = columns[setting];

  const sql = `
      UPDATE telegram.subscription
      SET ${column} = NOT ${column}
      WHERE chat_id = $1
        AND user_id = $2
      RETURNING ${column}
  `;

  const { rows } = await pool.query(sql, [chatId, userId]);

  return rows?.[0]?.[column] ?? null;
}
