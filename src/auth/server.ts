import { createServer, type IncomingMessage, type Server, type ServerResponse } from "http";
import { oauth } from "../consts";
import { loginHandler } from "./handler/login";
import { startHandler } from "./handler/start";

const prefix = "/telegram-notifications";
const startPattern = new RegExp(`^${prefix}/start/([^/]+)$`);

let server: Server | null = null;

async function handleRequest(req: IncomingMessage, res: ServerResponse) {
  const url = new URL(req.url ?? "/", "http://localhost");
  // Tolerate a trailing slash, as the previous Express routing did.
  const path = url.pathname.replace(/\/+$/, "") || "/";

  if (req.method === "GET" && path === `${prefix}/login`) {
    await loginHandler(url.searchParams, res);
    return;
  }

  const startMatch = req.method === "GET" ? path.match(startPattern) : null;
  if (startMatch) {
    await startHandler(startMatch[1], res);
    return;
  }

  res.writeHead(404, { "content-type": "text/plain; charset=utf-8" });
  res.end("Not Found");
}

export function startAuthServer() {
  server = createServer((req, res) => {
    handleRequest(req, res).catch((e) => {
      console.error("could not handle auth request", e);
      if (!res.headersSent) {
        res.writeHead(500, { "content-type": "text/plain; charset=utf-8" });
      }
      res.end("Internal Server Error");
    });
  });
  server.listen(oauth.serverPort);
}

export function stopAuthServer() {
  server?.close();
}
