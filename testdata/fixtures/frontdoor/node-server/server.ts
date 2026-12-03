// A small server: /add and /greet come from the mathops unit; /health and the 404 stay in Node.
import http from "node:http";
import { add, greet } from "./mathops.ts";

const TEXT = "text/plain; charset=utf-8";
const port = Number(process.env.PORT || 8080);

function send(res: http.ServerResponse, status: number, body: string) {
  res.writeHead(status, { "Content-Type": TEXT });
  res.end(body);
}

function route(req: http.IncomingMessage, res: http.ServerResponse) {
  const path = (req.url ?? "/").split("?")[0];
  const parts = path.split("/").slice(1);
  if (req.method === "GET" && path === "/health") {
    return send(res, 200, "ok\n");
  }
  if (req.method === "GET" && parts.length === 3 && parts[0] === "add") {
    if (!/^-?\d{1,6}$/.test(parts[1]) || !/^-?\d{1,6}$/.test(parts[2])) {
      return send(res, 400, "error: not a small integer\n");
    }
    return send(res, 200, `${add(Number(parts[1]), Number(parts[2]))}\n`);
  }
  if (req.method === "GET" && parts.length === 2 && parts[0] === "greet") {
    let name: string;
    try {
      name = decodeURIComponent(parts[1]);
    } catch {
      return send(res, 400, "error: bad escape\n");
    }
    return send(res, 200, greet(name) + "\n");
  }
  send(res, 404, "not found\n");
}

http.createServer(route).listen(port, "127.0.0.1");
