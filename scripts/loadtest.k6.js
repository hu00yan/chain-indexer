import http from "k6/http";
import ws from "k6/ws";
import { check, sleep } from "k6";
import { Rate, Trend } from "k6/metrics";

const BASE = __ENV.API_BASE || "http://127.0.0.1:8080";
const WS = __ENV.WS_BASE || BASE.replace(/^http/, "ws") + "/ws";
const ANCHOR =
  __ENV.ANCHOR_POOL || "0xd0b53d9277642d899df5c87a3966a349a798f224";

const errRate = new Rate("client_errors");
const statusDur = new Trend("status_ms", true);
const candlesDur = new Trend("candles_ms", true);

export const options = {
  scenarios: {
    // Dashboard-like polling of hot REST endpoints
    rest_hot: {
      executor: "ramping-vus",
      startVUs: 0,
      stages: [
        { duration: "10s", target: 20 },
        { duration: "30s", target: 40 },
        { duration: "20s", target: 80 },
        { duration: "10s", target: 0 },
      ],
      exec: "restHot",
    },
    // Heavier candle reads (Timescale + possible Gecko fallback)
    candles: {
      executor: "constant-vus",
      vus: 15,
      duration: "60s",
      exec: "candlesLoad",
      startTime: "5s",
    },
    ws_live: {
      executor: "constant-vus",
      vus: 20,
      duration: "60s",
      exec: "wsLive",
      startTime: "2s",
    },
  },
  thresholds: {
    http_req_failed: ["rate<0.05"],
    http_req_duration: ["p(95)<1500"],
    status_ms: ["p(95)<800"],
    candles_ms: ["p(95)<2000"],
    client_errors: ["rate<0.05"],
  },
};

function ok(res, name) {
  const pass = check(res, {
    [`${name} status 200`]: (r) => r.status === 200,
  });
  errRate.add(!pass || res.status >= 400);
  return pass;
}

export function restHot() {
  const paths = [
    "/api/v1/status",
    "/api/v1/tokens",
    "/api/v1/swaps?limit=50",
    "/api/v1/whales?limit=20",
  ];
  for (const path of paths) {
    const res = http.get(`${BASE}${path}`, { tags: { endpoint: path.split("?")[0] } });
    if (path.includes("status")) statusDur.add(res.timings.duration);
    ok(res, path);
  }
  sleep(0.15);
}

export function candlesLoad() {
  const qs = [
    "interval=1m&range=1h",
    "interval=1h&range=7d",
    "interval=5m&range=6h",
  ];
  const q = qs[Math.floor(Math.random() * qs.length)];
  const res = http.get(
    `${BASE}/api/v1/pools/${ANCHOR}/candles?${q}`,
    { tags: { endpoint: "candles" } },
  );
  candlesDur.add(res.timings.duration);
  ok(res, "candles");
  sleep(0.25);
}

export function wsLive() {
  const res = ws.connect(WS, {}, function (socket) {
    socket.on("open", () => {
      socket.setTimeout(() => socket.close(), 8000);
    });
    socket.on("error", () => {});
  });
  check(res, { "ws status 101": (r) => r && r.status === 101 });
  sleep(0.5);
}
