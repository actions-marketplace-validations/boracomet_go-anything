// A small JSON server for go-anything's `app record --http` and `app replay` tests. Tests copy
// it and change one thing (the status of POST /items, the X-Api-Version header, a price, the
// key order) to see that replay reports that one difference.
const http = require("node:http");

const STATUS_CREATED = 201;
const API_VERSION = "1";
const ITEMS = [
  { id: 1, name: "apple", price: 3 },
  { id: 2, name: "pear", price: 5 },
];
const port = Number(process.env.PORT || 8080);

function send(res, status, value) {
  const body = JSON.stringify(value);
  res.writeHead(status, {
    "Content-Type": "application/json",
    "X-Api-Version": API_VERSION,
    "Content-Length": Buffer.byteLength(body),
  });
  res.end(body);
}

function route(req, res, body) {
  const path = req.url.split("?")[0];
  const parts = path.split("/").slice(1);
  if (req.method === "GET" && path === "/items") {
    return send(res, 200, ITEMS);
  }
  if (req.method === "GET" && parts.length === 2 && parts[0] === "items") {
    const item = ITEMS.find((i) => String(i.id) === parts[1]);
    return item ? send(res, 200, item) : send(res, 404, { error: "no such item" });
  }
  if (req.method === "POST" && path === "/items") {
    let given;
    try {
      given = JSON.parse(body);
    } catch {
      return send(res, 400, { error: "not JSON" });
    }
    if (given === null || typeof given !== "object" || typeof given.name !== "string") {
      return send(res, 400, { error: "name is required" });
    }
    return send(res, STATUS_CREATED, { id: 3, name: given.name, price: given.price ?? 0 });
  }
  if (req.method === "GET" && path === "/time") {
    const now = new Date().toISOString().replace("Z", Math.floor(Math.random() * 1000).toString().padStart(3, "0") + "Z");
    return send(res, 200, { now });
  }
  send(res, 404, { error: "not found" });
}

http
  .createServer((req, res) => {
    const chunks = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => route(req, res, Buffer.concat(chunks).toString("utf8")));
  })
  .listen(port, "127.0.0.1");
