import { pool } from "./pool";
import { NotificationStatus } from "./types";

const sqlSetNotificationRead = `
    UPDATE notification
    SET status = ${NotificationStatus.Read}
    WHERE id = $1
`;

export async function markNotificationRead(notificationId: number) {
  const { rowCount } = await pool.query(sqlSetNotificationRead, [
    notificationId,
  ]);
  return rowCount === 1;
}
