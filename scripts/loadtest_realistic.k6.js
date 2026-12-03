import http from "k6/http";
import { check } from "k6";
import { Counter, Rate, Trend } from "k6/metrics";

const BASE = __ENV.API_BASE || "http://localhost:30080";
const TARGET_RPS = __ENV.TARGET_RPS ? parseInt(__ENV.TARGET_RPS, 10) : 0;
const DURATION = __ENV.DURATION || "20s";
const FORCE_REFRESH = __ENV.FORCE_REFRESH === "1";
const SIMULATE_CLIENT_IPS = __ENV.SIMULATE_CLIENT_IPS === "1";

const errRate = new Rate("http_errors");
const rate429 = new Counter("http_429_total");
const rate5xx = new Counter("http_5xx_total");

const candlesDur = new Trend("candles_ms", true);
const swapsDur = new Trend("swaps_ms", true);
const tokensDur = new Trend("tokens_ms", true);

const CANDLE_PARAMS = [
  "interval=1m&range=24h",
  "interval=5m&range=24h",
  "interval=1h&range=7d",
  "interval=1d&range=30d",
];

function buildOptions() {
  if (TARGET_RPS > 0) {
    const preVUs = Math.max(10, Math.min(200, Math.ceil(TARGET_RPS / 5)));
    const maxVUs = Math.max(50, Math.min(1000, TARGET_RPS));
    return {
      scenarios: {
        steady_state: {
          executor: "constant-arrival-rate",
          rate: TARGET_RPS,
          timeUnit: "1s",
          duration: DURATION,
          preAllocatedVUs: preVUs,
          maxVUs: maxVUs,
        },
      },
      thresholds: {
        http_errors: ["rate<0.05"],
      },
    };
  }

  return {
    scenarios: {
      stepped_steady_state: {
        executor: "ramping-arrival-rate",
        startRate: 50,
        timeUnit: "1s",
        preAllocatedVUs: 100,
        maxVUs: 1000,
        stages: [
          { target: 50, duration: "20s" },
          { target: 100, duration: "20s" },
          { target: 200, duration: "20s" },
          { target: 500, duration: "20s" },
          { target: 1000, duration: "20s" },
          { target: 2000, duration: "20s" },
        ],
      },
    },
    thresholds: {
      http_errors: ["rate<0.05"],
    },
  };
}

export const options = buildOptions();

export function setup() {
  const res = http.get(`${BASE}/api/v1/tokens`);
  if (res.status !== 200) {
    throw new Error(`setup failed: /api/v1/tokens returned ${res.status}`);
  }
  const body = res.json();
  const seen = new Set();
  const pools = [];
  for (const item of body.items || []) {
    if (item.primary_pool && !seen.has(item.primary_pool)) {
      seen.add(item.primary_pool);
      pools.push(item.primary_pool);
    }
  }
  if (pools.length === 0) {
    throw new Error("setup failed: no pools returned by /api/v1/tokens");
  }
  return { pools };
}

export default function (data) {
  const headers = SIMULATE_CLIENT_IPS
    ? { "X-Forwarded-For": `10.0.${Math.floor(__VU / 250) & 255}.${(__VU % 250) + 1}` }
    : undefined;
  const r = Math.random();
  let res;
  let endpoint;

  if (r < 0.5) {
    endpoint = "candles";
    const pool = data.pools[Math.floor(Math.random() * data.pools.length)];
    const qs = CANDLE_PARAMS[Math.floor(Math.random() * CANDLE_PARAMS.length)];
    const refresh = FORCE_REFRESH ? "&refresh=1" : "";
    res = http.get(`${BASE}/api/v1/pools/${pool}/candles?${qs}${refresh}`, {
      headers,
      tags: { endpoint: "candles" },
      timeout: "10s",
    });
    candlesDur.add(res.timings.duration);
  } else if (r < 0.8) {
    endpoint = "swaps";
    res = http.get(`${BASE}/api/v1/swaps?limit=50`, {
      headers,
      tags: { endpoint: "swaps" },
      timeout: "10s",
    });
    swapsDur.add(res.timings.duration);
  } else {
    endpoint = "tokens";
    res = http.get(`${BASE}/api/v1/tokens`, {
      headers,
      tags: { endpoint: "tokens" },
      timeout: "10s",
    });
    tokensDur.add(res.timings.duration);
  }

  if (res.status === 429) {
    rate429.add(1);
  } else if (res.status >= 500 || res.status === 0) {
    rate5xx.add(1);
  }

  const ok = check(res, {
    "status is 200": (resp) => resp.status === 200,
  });
  errRate.add(!ok);
}
