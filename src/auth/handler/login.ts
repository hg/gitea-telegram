import {
  msgGiteaAuthFailed,
  msgGiteaCodeEmpty,
  msgInvalidChatId,
  msgRequestFailed,
} from "../../messages";
import { GiteaApi } from "../../gitea";
import { gitea, oauth } from "../../consts";
import { subscribeUser } from "../../app";
import type { ServerResponse } from "http";
import { getChatIdFromState } from "../security";

function sendText(res: ServerResponse, status: number, text: string) {
  res.writeHead(status, { "content-type": "text/html; charset=utf-8" });
  res.end(text);
}

export async function loginHandler(query: URLSearchParams, res: ServerResponse) {
  const code = query.get("code");
  const state = query.get("state");
  if (!code || !state) {
    sendText(res, 400, msgGiteaCodeEmpty);
    return;
  }

  const chatId = getChatIdFromState(state);
  if (!chatId) {
    sendText(res, 400, msgInvalidChatId);
    return;
  }

  let access_token: string;
  try {
    ({ access_token } = await GiteaApi.oauthToken({
      client_id: oauth.clientId,
      client_secret: oauth.clientSecret,
      redirect_uri: oauth.redirectUrl,
      grant_type: "authorization_code",
      code,
    }));
  } catch (e) {
    console.error("could not exchange oauth code for token", e);
    sendText(res, 500, msgGiteaAuthFailed);
    return;
  }

  if (!access_token) {
    sendText(res, 500, msgGiteaAuthFailed);
    return;
  }

  try {
    await subscribeUser(access_token, chatId);
    res.writeHead(302, { location: gitea });
    res.end();
  } catch (e) {
    console.error("could not subscribe user", e);
    sendText(res, 500, msgRequestFailed);
  }
}
