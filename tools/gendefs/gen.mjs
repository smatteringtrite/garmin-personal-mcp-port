// SPDX-License-Identifier: 0BSD
// Writes defs/tools.json and defs/prompts.json: the definitions that the original server answers to
// tools/list and prompts/list, for the tools and prompts that the port has. This keeps names,
// descriptions, parameters, annotations and _meta identical to the original.
// Run: node tools/gendefs/gen.mjs <path to the unpacked npm package> <out dir>
import { spawn } from "node:child_process";
import { writeFileSync, mkdtempSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";

const [pkg, out] = process.argv.slice(2);
const TOOLS = ["listActivities", "getActivity", "getActivityWorkouts", "downloadActivityFit", "getActivityLaps",
  "getActivitySets", "getHrvRange", "getDailyHeartRate", "getSleep", "getWeight", "getBodyBattery",
  "getHeartRateZones", "getFitnessAge", "getDailySummary", "garminGet"];
const PROMPTS = ["run-review", "strength-review", "swim-review", "ride-review"];

const home = mkdtempSync(join(tmpdir(), "gendefs-"));
const child = spawn(process.execPath, [join(pkg, "dist/index.js")], {
  env: { PATH: process.env.PATH, HOME: home, GARMIN_DATA_DIR: join(home, "data") },
  stdio: ["pipe", "pipe", "inherit"],
});
let buf = "";
const answers = new Map();
child.stdout.on("data", (d) => {
  buf += d;
  let i;
  while ((i = buf.indexOf("\n")) >= 0) {
    const m = JSON.parse(buf.slice(0, i));
    buf = buf.slice(i + 1);
    answers.set(m.id, m);
    if (answers.has(1) && answers.has(2)) {
      const tools = answers.get(1).result.tools.filter((t) => TOOLS.includes(t.name));
      const prompts = answers.get(2).result.prompts.filter((p) => PROMPTS.includes(p.name));
      if (tools.length !== TOOLS.length || prompts.length !== PROMPTS.length) throw new Error("a tool or prompt is missing");
      writeFileSync(join(out, "tools.json"), JSON.stringify(tools, null, 1) + "\n");
      writeFileSync(join(out, "prompts.json"), JSON.stringify(prompts, null, 1) + "\n");
      child.kill();
    }
  }
});
const send = (m) => child.stdin.write(JSON.stringify(m) + "\n");
send({ jsonrpc: "2.0", id: 0, method: "initialize", params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "gendefs", version: "1" } } });
send({ jsonrpc: "2.0", method: "notifications/initialized" });
send({ jsonrpc: "2.0", id: 1, method: "tools/list" });
send({ jsonrpc: "2.0", id: 2, method: "prompts/list" });
