// SPDX-License-Identifier: 0BSD
// A fake Garmin Personal API with synthetic data: fake.mjs <port> <log file> [token mode]
// Port 0 takes a free one. It prints "ready <port>" when it listens.
import { createServer } from "node:http";
import { readFileSync, appendFileSync, writeFileSync } from "node:fs";
const [port, logFile, mode = "json"] = process.argv.slice(2);
writeFileSync(logFile, "");
let seed = 42;
const rnd = () => ((seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) / 4294967296);
const int = (a, b) => a + Math.floor(rnd() * (b - a + 1));
const pick = (l) => l[int(0, l.length - 1)];
const types = [["running", 1], ["trail_running", 1], ["treadmill_running", 1], ["cycling", 2], ["indoor_cycling", 2], ["mountain_biking", 2], ["lap_swimming", 5], ["strength_training", 4], ["walking", 11], ["hiking", 17], ["paddelball", 8], ["yoga", 43], ["other", 999]];
const acts = [];
for (let i = 0; i < 260; i++) {
  const [typeKey, sportTypeId] = pick(types);
  const a = { activityId: 20000000000 + i, activityName: pick(["Morning Run", "Park - Tempo 3x10", "Évening ride 🚴", "Legs", "Lunch Walk", "park long run", null]), startTimeLocal: `2026-10-${String(1 + (i % 28)).padStart(2, "0")} 07:${String(i % 60).padStart(2, "0")}:00`, activityType: { typeId: 1, typeKey, parentTypeId: 17 }, ownerId: 123456, ownerFullName: "Test Person", userProfileId: 77, deviceId: 3999 };
  const m = (p, k, v) => { if (rnd() < p) a[k] = typeof v === "function" ? v() : v; };
  m(0.9, "sportTypeId", pick([sportTypeId, sportTypeId, 2.5, "1"]));
  m(0.9, "distance", () => pick([0, int(100, 42195) + rnd(), "5000.5", null]));
  m(0.9, "duration", () => pick([int(60, 20000) + rnd(), "3600", 0]));
  m(0.8, "movingDuration", () => pick([int(1, 20000) + rnd(), 0, null]));
  m(0.8, "averageHR", () => pick([int(90, 180), 145.5]));
  m(0.8, "maxHR", () => int(120, 200));
  m(0.5, "averageRunningCadenceInStepsPerMinute", () => 150 + rnd() * 40);
  m(0.6, "elevationGain", () => pick([int(0, 1500), 12.3456]));
  m(0.3, "eventType", () => ({ typeId: 1, typeKey: pick(["race", "training", 5]) }));
  m(0.7, "activityTrainingLoad", () => rnd() * 300);
  m(0.7, "aerobicTrainingEffect", () => rnd() * 5);
  m(0.7, "anaerobicTrainingEffect", () => pick([rnd() * 3, 0, 2.25, 2.35, 0.05]));
  m(0.6, "trainingEffectLabel", () => pick(["TEMPO", "AEROBIC_BASE", "VO2MAX", 7]));
  if (rnd() < 0.7) for (let z = 1; z <= 5; z++) if (rnd() < 0.9) a[`hrTimeInZone_${z}`] = pick([rnd() * 2000, 0, null, "12.6"]);
  m(0.7, "calories", () => rnd() * 1200);
  m(0.5, "moderateIntensityMinutes", () => int(0, 90));
  m(0.5, "vigorousIntensityMinutes", () => int(0, 90));
  m(0.2, "averageSwolf", () => 30 + rnd() * 20);
  m(0.2, "poolLength", () => pick([2500, 5000, 0, "2500"]));
  m(0.2, "activeLengths", () => int(0, 80));
  m(0.2, "strokes", () => rnd() * 900);
  m(0.5, "differenceBodyBattery", () => -int(0, 30));
  m(0.5, "steps", () => int(0, 30000));
  m(0.4, "avgPower", () => rnd() * 400);
  m(0.4, "normPower", () => rnd() * 400);
  m(0.2, "grit", () => rnd() * 60);
  m(0.2, "avgFlow", () => rnd() * 10);
  m(0.5, "avgStrideLength", () => 80 + rnd() * 60);
  m(0.5, "avgGroundContactTime", () => 200 + rnd() * 100);
  m(0.5, "avgVerticalOscillation", () => 6 + rnd() * 5);
  m(0.5, "avgVerticalRatio", () => 5 + rnd() * 5);
  m(0.4, "avgGradeAdjustedSpeed", () => pick([2 + rnd() * 3, 0]));
  for (const d of ["1000", "1609", "5000", "10000", "21098", "42195"]) m(0.3, `fastestSplit_${d}`, () => pick([int(180, 15000) + rnd(), 0]));
  m(0.3, "splitSummaries", () => [{ splitType: "RWD_RUN", averageSpeed: pick([2.9, 0]), distance: 4321.9 }, { splitType: "RWD_WALK", duration: 612.4 }, { splitType: "INTERVAL_ACTIVE", duration: 5 }, "x"].slice(int(0, 2)));
  acts.push(a);
}
const big = { activityId: 20000000001, activityUUID: { uuid: "abc-def" }, summaryDTO: { startTimeLocal: "2026-10-01T07:00:00.0", distance: 10000.0, duration: 1e21, tiny: 1e-7, small: 0.000001, neg0: -0, bigInt: 12345678901234567890, exp: 1.5e300, frac: 0.1, third: 0.30000000000000004, int53: 9007199254740993, averageSpeed: 3.1415926535897931 },
  metadataDTO: { userInfoDto: { userProfilePk: 1, displayname: "x", fullname: "y" }, deviceMetaDataDTO: { deviceId: "1" }, onlyIds: { userId: 5, nested: { uuid: "u", samplePk: 3 } }, list: [{ userId: 1 }, { ok: 1, ownerDisplayName: "n" }, {}, null, [{ uuid: "z" }], "s"], empty: {}, emptyList: [] },
  "10": "ten", "2": "two", b: 1, "01": "not an index", "-1": "neg", text: "quote \" backslash \\ tab \t nl \n ctl \u0001 del \u007f sep \u2028 html <b>&amp; emoji 😀 é", displayName: "drop me", OWNERID: 9, UserProfileId: 4, id: 55, weirdNull: null, T: true, F: false };
const workouts = [{ workoutId: 9, workoutName: "W", description: null, ownerId: 3, steps: [{ stepIndex: 0, name: null, equipment: null, weight: null, intensity: "WARMUP", durationType: "TIME", durationValue: 600, nulls: { a: null, b: null }, arr: [null, 1, { x: null }, { y: 2, z: null }] }], author: { userProfilePk: null, displayName: null } }];
const night = (date, has = true) => has ? { id: 991, userProfilePK: 5, calendarDate: date, sleepTimeSeconds: 27000 + (date.charCodeAt(9) * 131) % 3000, deepSleepSeconds: 5400, lightSleepSeconds: 15000.5, remSleepSeconds: 6600, awakeSleepSeconds: 600, sleepStartTimestampLocal: 1794610000000 + date.charCodeAt(9) * 77777, sleepEndTimestampLocal: 1794640000000.9, sleepScores: { overall: { value: 81, qualifierKey: "GOOD" }, rem: { value: 70 } }, sleepNeed: { actual: 480, calendarDate: date, userProfilePk: 2 }, avgHeartRate: 51.5, averageSpO2Value: 95.4, lowestSpO2Value: 88, averageRespirationValue: 14.25, awakeCount: 2, avgSleepStress: 17.449, sleepScoreFeedback: "POSITIVE_LONG_AND_DEEP", nested: { id: 4, keep: 1 } } : { id: 992, sleepNeed: { actual: 500, calendarDate: date }, sleepStartTimestampLocal: null };
let tokens = 0, once401 = false;
const send = (res, status, body, type = "application/json") => { res.writeHead(status, type ? { "Content-Type": type } : {}); res.end(body); };
const server = createServer((req, res) => {
  const u = new URL(req.url, "http://x");
  const auth = req.headers.authorization ?? "";
  appendFileSync(logFile, JSON.stringify({ m: req.method, url: req.url, accept: req.headers.accept, auth: auth.split(" ")[0], authOK: auth === "ApiKey key-123" || /^Bearer tok\d+$/.test(auth) }) + "\n");
  const p = u.pathname, q = u.searchParams;
  if (req.method === "POST" && p === "/personalapitoken-service/personal-api/personal-api-key/token") {
    if (auth !== "ApiKey key-123") return send(res, 401, `{"error":"bad key ${auth}"}`);
    tokens++;
    if (mode === "plain") return send(res, 200, ` "tok${tokens}" \n`, "text/plain");
    if (mode === "nofield") return send(res, 200, `{"foo":1,"bar":2}`);
    if (mode === "badjson") return send(res, 200, `{"access_token": tok}`);
    if (mode === "empty") return send(res, 200, `  `, "");
    if (mode === "500") return send(res, 503, `down for ${auth}`, "text/html");
    if (mode === "space") return send(res, 200, `{"token":"a b"}`);
    return send(res, 200, JSON.stringify(mode === "camel" ? { accessToken: `tok${tokens}`, expiresIn: "86400" } : { access_token: `tok${tokens}`, expires_in: 86400, token_type: "Bearer" }));
  }
  if (!/^Bearer tok\d+$/.test(auth)) return send(res, 401, "no token");
  if (p === "/once401" && !once401) { once401 = true; return send(res, 401, "expired"); }
  if (p === "/always401") return send(res, 401, `{"message":"nope ${auth}"}`);
  if (p === "/needs-any") return req.headers.accept === "*/*" ? send(res, 200, `{"ok":true}`) : send(res, 406, "not acceptable");
  if (p === "/notjson") return send(res, 200, "hello <html> " + auth, "text/html");
  if (p === "/echo500") return send(res, 500, `boom ${auth} ` + "é😀".repeat(400));
  if (p === "/query-echo") return send(res, 200, JSON.stringify({ raw: u.search, pairs: [...q] }));
  if (p === "/sleep-service/custom") return send(res, 200, JSON.stringify({ id: 1, a: { id: 2, b: 3 }, list: [{ id: 3 }, { id: 4, c: 1 }] }));
  if (p === "/top-array") return send(res, 200, JSON.stringify([{ userId: 1 }, 1, [2, { deviceId: 2 }], { id: 9 }]));
  if (p === "/top-scalar") return send(res, 200, q.get("v") ?? "null");
  if (p === "/bom") return send(res, 200, "\uFEFF{\"a\":1}");
  if (p === "/activitylist-service/activities/search/activities") {
    const type = q.get("activityType"), sub = q.get("activitySubType");
    if (type && !["running", "cycling", "lap_swimming"].includes(type)) return send(res, 400, `{"message":"bad activityType"}`);
    if (sub && !["trail_running", "indoor_cycling"].includes(sub)) return send(res, 400, `{"message":"bad activitySubType"}`);
    if (q.get("startDate") === "2019-01-01") return send(res, 200, `{"message":"nothing here","userId":4}`);
    let list = acts.filter((a) => (!type || a.activityType.typeKey.endsWith(type)) && (!sub || a.activityType.typeKey === sub));
    if (q.get("endDate")) list = list.filter((a) => a.startTimeLocal.slice(0, 10) <= q.get("endDate"));
    const page = list.slice(Number(q.get("start")), Number(q.get("start")) + Number(q.get("limit")));
    if (Number(q.get("limit")) > 100) return send(res, 500, "page too large");
    return send(res, 200, JSON.stringify(q.get("startDate") === "2020-01-01" ? { activityList: page, total: list.length } : page));
  }
  let m;
  if ((m = /^\/activity-service\/activity\/(-?[\d.e+]+)$/.exec(p))) return m[1] === "404" ? send(res, 404, `{"message":"Not found"}`) : send(res, 200, JSON.stringify({ ...big, activityId: Number(m[1]) }).replace('"int53":9007199254740992', '"int53":9007199254740993').replace('"distance":10000', '"distance":10000.0'));
  if ((m = /^\/activity-service\/activity\/(\d+)\/workouts$/.exec(p))) return send(res, 200, JSON.stringify(m[1] === "1" ? [] : workouts));
  if ((m = /^\/download-service\/files\/activity\/(\d+)$/.exec(p))) {
    if (m[1] === "5001") return send(res, 200, readFileSync("gen/download.zip"), "application/zip");
    if (m[1] === "5002") return send(res, 200, readFileSync("gen/download.fit"), "application/octet-stream");
    if (m[1] === "5003") return send(res, 200, Buffer.from("504b0506" + "00".repeat(18), "hex"), "application/zip");
    if (m[1] === "5004") return send(res, 200, "this is not a fit file at all", "text/plain");
    return send(res, 404, `{"message":"no file"}`);
  }
  if (p === "/sleep-service/sleep/dailySleep") return send(res, 200, JSON.stringify(q.get("date") === "2026-11-02" ? night(q.get("date"), false) : q.get("date") === "2026-11-03" ? [] : night(q.get("date"))));
  if (p === "/sleep-service/sleep/dailySleepSummariesByDate") {
    if (q.get("startDate") === "2026-10-01") return send(res, 200, `{"message":"not a list","id":3}`);
    const out = [];
    for (let d = new Date(q.get("startDate") + "T00:00:00Z"); d.toISOString().slice(0, 10) <= q.get("endDate"); d = new Date(+d + 864e5)) {
      const day = d.toISOString().slice(0, 10);
      if (day.endsWith("5")) continue;
      out.push(night(day, !day.endsWith("7")));
    }
    return send(res, 200, JSON.stringify(out));
  }
  if (p.startsWith("/hrv-service/hrv/daily/")) return send(res, 200, JSON.stringify({ hrvSummaries: [{ calendarDate: "2026-11-01", weeklyAvg: 48, lastNightAvg: 51, lastNight5MinHigh: 77, baseline: { lowUpper: 40, balancedLow: 44, balancedUpper: 58, markerValue: 0.45833334 }, status: "BALANCED", feedbackPhrase: "HRV_BALANCED_2", createTimeStamp: "2026-11-01T06:10:11.123" }], userProfilePk: 99 }));
  if (p === "/wellness-service/wellness/dailyHeartRate") return send(res, 200, JSON.stringify({ userProfilePK: 3, calendarDate: q.get("date"), restingHeartRate: 47, heartRateValues: [[1794610000000, 51], [1794610120000, null]], heartRateValueDescriptors: [{ key: "timestamp", index: 0 }] }));
  if (p.startsWith("/weight-service/weight/range/")) return send(res, 200, JSON.stringify({ dailyWeightSummaries: [{ summaryDate: "2026-11-01", numOfWeightEntries: 1, latestWeight: { samplePk: 1, date: 1794610000000, weight: 72500.0, bmi: 22.400000000000002, bodyFat: null, sourceType: q.get("includeAll") ? "ALL" : "LATEST" }, allWeightMetrics: [] }], totalAverage: { weight: 72480.5 }, previousDateWeight: { samplePk: null }, nextDateWeight: { samplePk: 4, weight: null } }));
  if (p === "/wellness-service/wellness/bodyBattery/reports/daily") return send(res, 200, JSON.stringify([{ date: q.get("startDate"), charged: 61, drained: 55, bodyBatteryValuesArray: [[1794610000000, 5], [1794610180000, 6]], bodyBatteryActivityEvent: [{ eventType: "SLEEP", deviceId: 1, bodyBatteryImpact: 60 }] }]));
  if (p === "/biometric-service/heartRateZones/v2") return send(res, 200, JSON.stringify([{ trainingMethod: "HR_RESERVE", restingHeartRateUsed: 47, zone1Floor: 110, zone5Floor: 169, maxHeartRateUsed: 188, sport: "DEFAULT", changeState: "CHANGED" }]));
  if (p.startsWith("/fitnessage-service/fitnessage/v2/")) return send(res, 200, JSON.stringify({ chronologicalAge: 40, fitnessAge: 33.38746, achievableFitnessAge: 31.5, components: { rhr: { value: 47 }, bmi: { value: 22.4, targetValue: 21.9 } }, stale: false }));
  if (p === "/usersummary-service/usersummary/daily") return send(res, 200, JSON.stringify({ userProfileId: 1, userDailySummaryId: 2, calendarDate: q.get("calendarDate"), uuid: "x", totalSteps: 10432, rule: { typeId: 3, typeKey: "private" }, privacyProtected: false }));
  if (p === "/usersummary-service/v2/dailysummaries") return send(res, 200, JSON.stringify([{ calendarDate: q.get("startDate"), steps: { total: 9000 }, ownerId: 5 }]));
  send(res, 404, `{"message":"no such path ${p}"}`);
}).listen(Number(port), "127.0.0.1", () => console.log("ready " + server.address().port));
