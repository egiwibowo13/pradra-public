// k6 baseline load test for the real-time prediction endpoint (P-062).
//
// Establishes a latency baseline for POST /api/v1/predict/{capability}. Run
// against a running control plane with a deployed capability.
//
// Usage:
//   k6 run \
//     -e BASE_URL=http://localhost:8080 \
//     -e TOKEN=<jwt-or-api-token> \
//     -e CAPABILITY_ID=<uuid> \
//     -e INPUTS='{"age":33,"income":55}' \
//     scripts/k6/predict.js
//
// The p95 threshold below is the initial serving budget; tighten it once a
// real baseline is recorded on representative hardware.

import http from "k6/http";
import { check, sleep } from "k6";

const BASE_URL = __ENV.BASE_URL || "http://localhost:8080";
const TOKEN = __ENV.TOKEN || "";
const CAPABILITY_ID = __ENV.CAPABILITY_ID || "";
const INPUTS = __ENV.INPUTS || '{"age":33,"income":55}';

export const options = {
  scenarios: {
    ramp: {
      executor: "ramping-vus",
      startVUs: 1,
      stages: [
        { duration: "20s", target: 10 },
        { duration: "40s", target: 25 },
        { duration: "20s", target: 0 },
      ],
      gracefulStop: "5s",
    },
  },
  thresholds: {
    // Serving budget: 95% of predictions under 300ms, error rate under 1%.
    http_req_duration: ["p(95)<300"],
    http_req_failed: ["rate<0.01"],
  },
};

export default function () {
  if (!CAPABILITY_ID) {
    throw new Error("CAPABILITY_ID env var is required");
  }
  const url = `${BASE_URL}/api/v1/predict/${CAPABILITY_ID}`;
  const payload = JSON.stringify({ inputs: JSON.parse(INPUTS) });
  const params = {
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${TOKEN}`,
    },
  };
  const res = http.post(url, payload, params);
  check(res, {
    "status is 200": (r) => r.status === 200,
    "has outputs": (r) => {
      try {
        return r.json("data.outputs") !== undefined;
      } catch (e) {
        return false;
      }
    },
  });
  sleep(0.1);
}
