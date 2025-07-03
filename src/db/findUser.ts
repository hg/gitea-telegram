import { pool } from "./pool";

export interface FindUserResult {
  readonly id: number;
  readonly name: string;
}

const sqlFindUser = `
    SELECT usr.id,
           usr.name
    FROM access_token
             JOIN "user" usr ON usr.id = access_token.uid
    WHERE $1 LIKE '%' || token_last_eight
`;

export async function findUser(
  token: string
): Promise<FindUserResult | undefined> {
  const res = await pool.query<FindUserResult>(sqlFindUser, [token]);
  return res.rows[0];
}
