import { pool } from "./pool";

const sqlSaveToken = `
    INSERT INTO telegram.token(user_id, token)
    VALUES ($1, $2)
    ON CONFLICT(user_id) DO UPDATE SET token = EXCLUDED.token
`;

export async function saveToken(userId: number, token: string) {
  const res = await pool.query(sqlSaveToken, [userId, token]);
  return res.rowCount === 1;
}
