import { PoolConfig } from "pg";

// Load .env.local before .env so local values win; loadEnvFile
// never overrides variables already set in the process environment.
for (const path of [".env.local", ".env"]) {
  try {
    process.loadEnvFile(path);
  } catch (e) {
    if ((e as NodeJS.ErrnoException).code !== "ENOENT") {
      throw e;
    }
  }
}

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

export const notificationCheckMs = Number(process.env.NOTIFICATION_CHECK_PERIOD) || 10_000;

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

// Optional notification whitelist, chiefly a safety guard for
// non-production runs against a production database. Set
// ALLOWED_GITEA_USERNAMES to a comma-separated list of Gitea
// usernames to notify only those users.
function parseAllowedGiteaUsernames(): readonly string[] | null {
  const usernames = (process.env.ALLOWED_GITEA_USERNAMES ?? "")
    .split(",")
    .map((name) => name.trim().toLowerCase())
    .filter(Boolean);
  if (usernames.length > 0) {
    return usernames;
  }
  if (process.env.NODE_ENV === "production") {
    return null;
  }
  throw new Error("ALLOWED_GITEA_USERNAMES is empty and NODE_ENV ≠ production");
}

export const allowedGiteaUsernames = parseAllowedGiteaUsernames();
