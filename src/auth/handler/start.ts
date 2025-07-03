import { msgInvalidChatId } from "../../messages";
import { gitea, oauth } from "../../consts";
import { Request, Response } from "express";
import { createState } from "../security";

export async function startHandler(
  req: Request<{ chatId?: string }>,
  res: Response
) {
  const chatId = Number(req.params.chatId);
  if (!chatId) {
    res.status(400).send(msgInvalidChatId);
    return;
  }

  const search = new URLSearchParams({
    client_id: oauth.clientId,
    redirect_uri: oauth.redirectUrl,
    response_type: "code",
    state: createState(chatId),
  });

  res.redirect(`${gitea}login/oauth/authorize?${search}`);
}
