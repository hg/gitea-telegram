import dotenv from "dotenv-flow";
import { PoolConfig } from "pg";

dotenv.config();

export const gitea = process.env.GITEA_URL || "";

export const giteaUrl = new URL(gitea);

export const telegramToken = process.env.TELEGRAM_TOKEN || "";

export const oauth = {
  clientId: process.env.OAUTH_CLIENT_ID || "",
  clientSecret: process.env.OAUTH_CLIENT_SECRET || "",
  serverPort: Number(process.env.WEB_SERVER_PORT) || 3000,
  stateSecret: process.env.OAUTH_STATE_SECRET || "",
  startUrl: `${gitea}telegram-notifications/start`,
  redirectUrl: `${gitea}telegram-notifications/login`,
};

export const notificationCheckMs =
  Number(process.env.NOTIFICATION_CHECK_PERIOD) || 10_000;

export const poolConfig: PoolConfig = {
  host: process.env.DB_HOST,
  port: Number(process.env.DB_PORT),
  database: process.env.DB_NAME,
  user: process.env.DB_USER,
  password: process.env.DB_PASS,
};

export const giteaAuth = {
  token: process.env.GITEA_TOKEN || "",
  basic: process.env.GITEA_AUTH_BASIC || "",
};

export const googleApiKey = process.env.GOOGLE_API_KEY || "";
