// A server that mails a welcome note on each signup, over SMTP at SMTP_HOST:SMTP_PORT.
// MAILS=0 is the port that forgets the email; MAILS=2 sends it twice.
const http = require("http");
const net = require("net");

const mails = Number(process.env.MAILS ?? "1");

function sendMail(to, subject, text) {
  return new Promise((resolve, reject) => {
    const sock = net.connect(Number(process.env.SMTP_PORT), process.env.SMTP_HOST);
    const lines = [
      "EHLO localhost",
      "MAIL FROM:<app@example.test>",
      `RCPT TO:<${to}>`,
      "DATA",
      [
        "From: App <app@example.test>",
        `To: ${to}`,
        `Subject: ${subject}`,
        `Date: ${new Date().toUTCString()}`,
        `Message-ID: <${Date.now()}.${Math.random()}@example.test>`,
        "Content-Type: text/plain; charset=utf-8",
        "",
        text,
        ".",
      ].join("\r\n"),
      "QUIT",
    ];
    let buf = "";
    sock.setEncoding("utf8");
    sock.on("data", (d) => {
      buf += d;
      // One command per reply line (the greeting first, EHLO answers with two lines).
      let i;
      while ((i = buf.indexOf("\r\n")) >= 0) {
        const reply = buf.slice(0, i);
        buf = buf.slice(i + 2);
        if (reply[3] === "-") continue;
        const next = lines.shift();
        if (next === undefined) continue;
        sock.write(next + "\r\n");
      }
    });
    sock.on("error", reject);
    sock.on("close", resolve);
  });
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url, "http://localhost");
  if (req.method === "POST" && url.pathname === "/signup") {
    const name = url.searchParams.get("name") || "nobody";
    for (let i = 0; i < mails; i++) {
      await sendMail(`${name}@example.test`, "welcome", `hi ${name}`);
    }
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ ok: true, user: name }) + "\n");
    return;
  }
  res.writeHead(404, { "Content-Type": "application/json" });
  res.end(JSON.stringify({ error: "not found" }) + "\n");
});
server.listen(Number(process.env.PORT), "127.0.0.1");
