import { oauth } from "../consts";
import { loginHandler } from "./handler/login";
import express from "express";
import { startHandler } from "./handler/start";

const server = express();
const prefix = "/telegram-notifications";

server.get(`${prefix}/start/:chatId`, startHandler);
server.get(`${prefix}/login`, loginHandler);

export function startAuthServer() {
  server.listen(oauth.serverPort);
}
