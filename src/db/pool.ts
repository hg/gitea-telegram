import { Pool } from "pg";
import { poolConfig } from "../consts";

export const pool = new Pool(poolConfig);

pool.on("error", (err) => {
  console.error("pg pool error", err);
});
