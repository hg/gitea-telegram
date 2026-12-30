import { EmptyObject } from "../../types";
import {
  msgGiteaAuthFailed,
  msgGiteaCodeEmpty,
  msgInvalidChatId,
  msgRequestFailed,
} from "../../messages";
import { GiteaApi } from "../../gitea";
import { gitea, oauth } from "../../consts";
import { subscribeUser } from "../../app";
import { Request, Response } from "express";
import { getChatIdFromState } from "../security";

interface LoginQuery {
  code?: string;
  state?: string;
}

export async function loginHandler(
  req: Request<EmptyObject, string, EmptyObject, LoginQuery>,
  res: Response,
) {
  const { code, state } = req.query;
  if (!code || !state) {
    res.status(400).send(msgGiteaCodeEmpty);
    return;
  }

  const chatId = getChatIdFromState(state);
  if (!chatId) {
    res.status(400).send(msgInvalidChatId);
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
    res.status(500).send(msgGiteaAuthFailed);
    return;
  }

  if (!access_token) {
    res.status(500).send(msgGiteaAuthFailed);
    return;
  }

  try {
    await subscribeUser(access_token, chatId);
    res.redirect(gitea);
  } catch (e) {
    console.error("could not subscribe user", e);
    res.status(500).send(msgRequestFailed);
  }
}
