import crypto from "crypto";
import { oauth } from "../consts";
import { base64ToText, textToBase64 } from "../util";
import { timeout } from "../timeout";

function hmac() {
  return crypto.createHmac("sha256", oauth.stateSecret);
}

interface AuthState {
  // ID чата
  id: number;

  // timestamp окончания валидности токена (в секундах)
  ts: number;
}

export function createState(chatId: number): string {
  const end = Math.ceil(+new Date() / timeout.second) + 600;
  const state: AuthState = { id: chatId, ts: end };

  const encodedState = textToBase64(JSON.stringify(state));
  const stateHmac = hmac().update(encodedState).digest("base64");

  return `${encodedState}:${stateHmac}`;
}

export function getChatIdFromState(stateStr: string): number | null {
  if (!stateStr) {
    console.error("invalid state: empty");
    return null;
  }

  const [jsonBase64, hmacStr] = stateStr.split(":");
  if (!jsonBase64 || !hmacStr) {
    console.error("invalid state: json or hmac are empty", jsonBase64, hmacStr);
    return null;
  }

  const validHmac = hmac().update(jsonBase64).digest();
  const hmacBuf = Buffer.from(hmacStr, "base64");

  if (validHmac.length !== hmacBuf.length) {
    console.error("invalid state: invalid hmac length", hmacStr);
    return null;
  }

  const eq = crypto.timingSafeEqual(validHmac, hmacBuf);
  if (!eq) {
    console.error("invalid state: invalid hmac", hmacStr);
    return null;
  }

  const json = base64ToText(jsonBase64);
  if (!json) {
    console.error("invalid state: could not decode json", jsonBase64);
    return null;
  }

  let state: AuthState | null = null;
  try {
    state = JSON.parse(json);
  } catch (e) {
    console.error("invalid state: json parse failed", e);
    return null;
  }
  if (!state?.id || !state.ts) {
    console.error("invalid state: json.parse returned junk", state);
    return null;
  }

  const now = new Date();
  const end = new Date(state.ts * timeout.second);
  if (end < now) {
    console.error("invalid state: end of life reached", end, now);
    return null;
  }

  return state.id;
}
