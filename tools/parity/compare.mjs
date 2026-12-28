// SPDX-License-Identifier: 0BSD
// compare.mjs <node.json> <go.json> <requests.json>: shows the answers that differ, and fails if there are any.
import { readFileSync } from "node:fs";
const [a, b, reqFile] = process.argv.slice(2);
const A = JSON.parse(readFileSync(a)), B = JSON.parse(readFileSync(b)), R = JSON.parse(readFileSync(reqFile));
let same = 0, diff = 0, errs = 0;
const sortKeys = (v) => Array.isArray(v) ? v.map(sortKeys) : v && typeof v === "object" ? Object.fromEntries(Object.keys(v).sort().map((k) => [k, sortKeys(v[k])])) : v;
const norm = (s) => JSON.stringify(sortKeys(JSON.parse(s))).replaceAll(/\/data-(node|go)\//g, "/data-X/");
for (let i = 0; i < R.length; i++) {
  const x = norm(JSON.stringify(A[i])), y = norm(JSON.stringify(B[i]));
  if (A[i]?.isError) errs++;
  if (x === y) { same++; continue; }
  diff++;
  if (diff <= 6) {
    let k = 0; while (k < x.length && x[k] === y[k]) k++;
    console.log(`--- #${i} ${JSON.stringify(R[i].params).slice(0, 160)}\n node: ${x.slice(Math.max(0, k - 150), k + 200)}\n go:   ${y.slice(Math.max(0, k - 150), k + 200)}`);
  }
}
console.log(`same ${same}, different ${diff}, of ${R.length} (node answered isError for ${errs})`);
if (diff > 0) process.exit(1);
