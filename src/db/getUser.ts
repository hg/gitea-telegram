import { pool } from "./pool";

export interface GetUserResult {
  readonly id: number;
  readonly name: string;
  readonly token?: string;
}

const sqlGetUser = `
    SELECT usr.id,
           usr.name,
           token.token
    FROM "user" usr
             LEFT JOIN telegram.token ON token.user_id = usr.id
    WHERE usr.id = $1
`;

export async function getUser(
  userId: number
): Promise<GetUserResult | undefined> {
  const { rows } = await pool.query<GetUserResult>(sqlGetUser, [userId]);
  return rows[0];
}
