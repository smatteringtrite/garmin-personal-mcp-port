// SPDX-License-Identifier: 0BSD
// Writes random synthetic FIT files (no real data) for the parity test: genfit.mjs <out dir> <count> <seed>
import { Encoder, Profile } from "@garmin/fitsdk";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { zipSync } from "fflate";

const [out, countArg, seedArg] = process.argv.slice(2);
let seed = Number(seedArg ?? 1) >>> 0;
const rnd = () => ((seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) / 4294967296);
const int = (a, b) => a + Math.floor(rnd() * (b - a + 1));
const pick = (list) => list[int(0, list.length - 1)];
const maybe = (p, o, k, v) => { if (rnd() < p) o[k] = typeof v === "function" ? v() : v; };
const M = Profile.MesgNum;
const cats = Object.keys(Profile.types.exerciseCategory).map(Number);

function fitFile(mesgs) {
  const e = new Encoder();
  e.onMesg(M.FILE_ID, { manufacturer: "development", product: 1, timeCreated: new Date(0), type: "activity" });
  for (const [n, m] of mesgs) e.onMesg(n, m);
  return e.close();
}

function runFile(sport) {
  const mesgs = [];
  const planned = rnd() < 0.6;
  const nSteps = int(1, 7);
  if (planned) {
    if (rnd() < 0.9) mesgs.push([M.WORKOUT, rnd() < 0.85 ? { wktName: pick(["Intervals 6x400", "Tempo – 20′", "Easy", "Ünïcödé \"quoted\"\\name"]) } : { sport: 1 }]);
    for (let i = 0; i < nSteps; i++) {
      const s = { messageIndex: i };
      maybe(0.9, s, "intensity", () => int(0, 6));
      const tt = pick([0, 1, 2, 3, 4, 5, 13, 23, undefined]);
      if (tt !== undefined) s.targetType = tt;
      const dt = pick([0, 1, 5, 6, 29, 28, undefined]);
      if (dt !== undefined) s.durationType = dt;
      maybe(0.7, s, "durationValue", () => pick([int(0, 5), int(1000, 600000)]));
      if (rnd() < 0.3) s.targetValue = int(0, 5);
      if (rnd() < 0.8) {
        if (tt === 0) { s.customTargetValueLow = int(0, 4500); s.customTargetValueHigh = int(1500, 6000); }
        else if (tt === 1) { s.customTargetValueLow = int(40, 290); s.customTargetValueHigh = int(60, 320); }
        else if (tt === 3) { s.customTargetValueLow = int(60, 100); s.customTargetValueHigh = int(70, 110); }
        else if (tt === 4) { s.customTargetValueLow = int(100, 1500); s.customTargetValueHigh = int(500, 1800); }
        else { s.customTargetValueLow = int(0, 20); s.customTargetValueHigh = int(0, 20); }
      }
      mesgs.push([M.WORKOUT_STEP, s]);
    }
  }
  const laps = int(0, 14);
  for (let i = 0; i < laps; i++) {
    const l = {};
    maybe(0.95, l, "totalDistance", () => pick([int(0, 30), int(100, 5000) + rnd(), 400, 1000, 25, 50]));
    maybe(0.95, l, "totalTimerTime", () => pick([int(0, 10), int(20, 1800) + rnd(), 96, 360]));
    const sp = pick([0, 0.5 + rnd() * 5, 2.5 + rnd(), 3.33]);
    const how = int(0, 3);
    if (how === 0 || how === 2) l.avgSpeed = sp;
    if (how === 1 || how === 2) l.enhancedAvgSpeed = sp + (how === 2 ? 0.2 : 0);
    maybe(0.8, l, "avgHeartRate", () => int(0, 200));
    maybe(0.6, l, "maxHeartRate", () => int(100, 210));
    maybe(0.8, l, "avgCadence", () => int(0, 110));
    maybe(0.5, l, "avgFractionalCadence", () => int(0, 127) / 128);
    maybe(0.5, l, "totalAscent", () => int(0, 300));
    maybe(0.5, l, "totalDescent", () => int(0, 300));
    maybe(0.5, l, "avgPower", () => int(0, 500));
    maybe(0.5, l, "avgStanceTime", () => int(1500, 3500) / 10);
    maybe(0.5, l, "avgVerticalRatio", () => int(500, 1200) / 100);
    maybe(0.5, l, "avgVerticalOscillation", () => int(500, 1200) / 10);
    maybe(0.5, l, "avgStepLength", () => int(6000, 14000) / 10);
    maybe(0.85, l, "intensity", () => pick([0, 1, 2, 3, 4, 5, 6, 0, 5, 9]));
    maybe(0.7, l, "lapTrigger", () => int(0, 9));
    maybe(planned ? 0.85 : 0.2, l, "wktStepIndex", () => int(0, nSteps));
    maybe(0.5, l, "sport", () => pick([1, 2, 5, 11, 0]));
    maybe(0.5, l, "totalCycles", () => int(0, 2000));
    maybe(0.5, l, "swimStroke", () => int(0, 9));
    maybe(0.5, l, "numActiveLengths", () => int(0, 40));
    maybe(0.5, l, "avgSwolf", () => int(0, 60));
    mesgs.push([M.LAP, l]);
  }
  if (sport !== undefined) mesgs.push([M.SESSION, { sport }]);
  else if (rnd() < 0.5) mesgs.push([M.SESSION, { totalDistance: 5 }]);
  return fitFile(mesgs);
}

function swimFile() {
  const mesgs = [];
  const laps = int(1, 16);
  let prev;
  for (let i = 0; i < laps; i++) {
    const l = rnd() < 0.5 && prev ? { ...prev, enhancedAvgSpeed: prev.enhancedAvgSpeed * (0.9 + rnd() * 0.2) }
      : { totalDistance: pick([25, 50, 100, 200, 0]), totalTimerTime: int(10, 300), enhancedAvgSpeed: pick([0, 0.8 + rnd()]), intensity: pick([0, 1, 5]), sport: 5 };
    maybe(0.7, l, "swimStroke", () => int(0, 6));
    maybe(0.7, l, "numActiveLengths", () => int(0, 8));
    maybe(0.7, l, "avgSwolf", () => int(0, 50));
    maybe(0.7, l, "totalCycles", () => int(0, 80));
    prev = l;
    mesgs.push([M.LAP, { ...l }]);
  }
  mesgs.push([M.SESSION, { sport: 5 }]);
  return fitFile(mesgs);
}

function strengthFile() {
  const mesgs = [];
  const exercises = Array.from({ length: int(1, 6) }, () => {
    const c = pick([...cats, 65534, 65534, 0, 28, 13, 500]);
    return { c, s: pick([undefined, int(0, 40), int(0, 5), 999]) };
  });
  for (const e of exercises) {
    if (rnd() < 0.4) {
      const t = { wktStepName: pick(["My Press", "Custom  move", " ", "Ïñt"]) };
      maybe(0.9, t, "exerciseCategory", e.c);
      if (e.s !== undefined) maybe(0.9, t, "exerciseName", e.s);
      mesgs.push([M.EXERCISE_TITLE, t]);
    }
  }
  const planned = rnd() < 0.7;
  let n = 0;
  const stepOf = [];
  if (planned) {
    if (rnd() < 0.92) mesgs.push([M.WORKOUT, { wktName: pick(["Legs", "Push A", "Full body"]) }]);
    const push = (s) => { mesgs.push([M.WORKOUT_STEP, { messageIndex: n, ...s }]); return n++; };
    for (const e of exercises) {
      const start = n;
      const ex = { intensity: pick([0, 0, 0, 2, 3]), exerciseCategory: e.c };
      if (e.s !== undefined) ex.exerciseName = e.s;
      const kind = int(0, 3);
      if (kind === 0) { ex.durationType = 29; ex.durationValue = int(1, 15); }
      else if (kind === 1) { ex.durationType = 5; ex.targetType = 23; ex.customTargetValueLow = int(4, 10); ex.targetValue = pick([0, int(4, 15)]); }
      else if (kind === 2) { ex.durationType = 0; ex.durationValue = int(10, 90) * 1000; }
      else { ex.durationType = 5; }
      stepOf.push(push(ex));
      if (rnd() < 0.8) push({ intensity: 1, durationType: pick([0, 0, 5]), durationValue: pick([10000, 20000, 60000, 90000, 120000]) });
      if (rnd() < 0.6) {
        push({ durationType: 6, durationValue: pick([start, start, n - 1]), targetValue: pick([2, 3, 4, 1, 0]) });
        if (rnd() < 0.7) push({ intensity: 1, durationType: pick([0, 5]), durationValue: pick([30000, 120000, 15000]) });
      }
    }
  }
  const sets = int(0, 25);
  for (let i = 0; i < sets; i++) {
    const k = int(0, exercises.length - 1), e = exercises[k];
    const s = { setType: pick([1, 1, 1, 0]) };
    if (s.setType === 1) {
      maybe(0.9, s, "repetitions", () => int(0, 20));
      maybe(0.7, s, "weight", () => pick([0, int(1, 4000) / 16]));
      maybe(0.8, s, "duration", () => int(1, 120000) / 1000);
      if (rnd() < 0.9) s.category = rnd() < 0.1 ? [e.c, 3] : [e.c];
      if (e.s !== undefined && rnd() < 0.9) s.categorySubtype = [e.s];
      if (planned) maybe(0.85, s, "wktStepIndex", () => pick([stepOf[k], stepOf[k], int(0, n)]));
    } else {
      maybe(0.9, s, "duration", () => int(1, 200000) / 1000);
    }
    mesgs.push([M.SET, s]);
  }
  if (rnd() < 0.5) mesgs.push([M.SET, { setType: 1, duration: 17.5, category: [65534] }], [M.SET, { setType: 0, duration: 2 }]);
  mesgs.push([M.SESSION, { sport: 10, subSport: 20 }]);
  return fitFile(mesgs);
}

mkdirSync(out, { recursive: true });
const ids = [];
for (let i = 0; i < Number(countArg); i++) {
  const kind = i % 4;
  let data;
  try {
    data = kind === 0 ? runFile(1) : kind === 1 ? strengthFile() : kind === 2 ? swimFile() : runFile(pick([1, 2, 11, 17, 5, 0, undefined, 1]));
  } catch (e) { console.error("skip", i, e.message); continue; }
  if (i % 37 === 36) data = data.slice(0, data.length - 3); // a cut file
  if (i % 41 === 40) data[data.length - 1] ^= 0xff; // a bad CRC
  const id = 1000 + i;
  writeFileSync(join(out, `${id}.fit`), data);
  ids.push(id);
}
// the requests for them
writeFileSync(join(out, "requests.json"), JSON.stringify(ids.flatMap((activityId) =>
  ["getActivityLaps", "getActivitySets"].map((name) => ({ params: { name, arguments: { activityId } } })))));
// a zip and a raw file for the download path
const sample = runFile(1);
writeFileSync(join(out, "download.zip"), zipSync({ "notes.txt": new Uint8Array([1]), "123_ACTIVITY.FIT": sample }));
writeFileSync(join(out, "download.fit"), sample);
console.log(ids.length, "files");
