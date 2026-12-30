import { msgInvalidChatId } from "../../messages";
import { gitea, oauth } from "../../consts";
import type { ServerResponse } from "http";
import { createState } from "../security";

function sendText(res: ServerResponse, status: number, text: string) {
  res.writeHead(status, { "content-type": "text/html; charset=utf-8" });
  res.end(text);
}

export async function startHandler(chatIdParam: string, res: ServerResponse) {
  const chatId = Number(chatIdParam);
  if (!chatId) {
    sendText(res, 400, msgInvalidChatId);
    return;
  }

  const search = new URLSearchParams({
    client_id: oauth.clientId,
    redirect_uri: oauth.redirectUrl,
    response_type: "code",
    state: createState(chatId),
  });

  res.writeHead(302, { location: `${gitea}login/oauth/authorize?${search}` });
  res.end();
}
