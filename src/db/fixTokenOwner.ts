import { pool } from "./pool";

const sqlFixTokenOwner = `
    UPDATE access_token
    SET uid = $1
    WHERE $2 LIKE '%' || token_last_eight
`;

export async function fixTokenOwner(userId: number, token: string) {
  await pool.query(sqlFixTokenOwner, [userId, token]);
}
