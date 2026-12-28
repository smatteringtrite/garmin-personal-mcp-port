// SPDX-License-Identifier: 0BSD
// drive.mjs <out.json> <requests.json> -- <server command...>: sends each request and waits for its answer.
import { spawn } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
const i = process.argv.indexOf("--");
const [outFile, reqFile] = process.argv.slice(2, i);
const cmd = process.argv.slice(i + 1);
const child = spawn(cmd[0], cmd.slice(1), { stdio: ["pipe", "pipe", "inherit"] });
let buf = "";
const waiting = new Map();
child.stdout.on("data", (d) => {
  buf += d;
  let j;
  while ((j = buf.indexOf("\n")) >= 0) {
    const line = buf.slice(0, j); buf = buf.slice(j + 1);
    if (!line.trim()) continue;
    const m = JSON.parse(line);
    waiting.get(m.id)?.(m);
  }
});
let id = 0;
const call = (method, params) => new Promise((res) => { const n = ++id; waiting.set(n, res); child.stdin.write(JSON.stringify({ jsonrpc: "2.0", id: n, method, params }) + "\n"); });
await call("initialize", { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "parity", version: "1" } });
child.stdin.write(JSON.stringify({ jsonrpc: "2.0", method: "notifications/initialized" }) + "\n");
const out = [];
for (const r of JSON.parse(readFileSync(reqFile, "utf8"))) {
  const m = await call(r.method ?? "tools/call", r.params);
  out.push(m.error ? { error: m.error } : m.result);
}
writeFileSync(outFile, JSON.stringify(out));
child.stdin.end();
setTimeout(() => child.kill(), 500);
