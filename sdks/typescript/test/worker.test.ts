/**
 * Worker runtime tests against an in-process HTTP server standing in for the
 * platform. The worker is the piece with real failure modes — a refused
 * manifest, a thrown handler, a shutdown mid-flight — so those are what these
 * assert, not the happy path alone.
 */
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import { after, before, test } from "node:test";

import { tool } from "../src/tool.ts";
import { runWorker } from "../src/worker.ts";

const ORG = "00000000-0000-0000-0000-0000000000aa";

interface Recorded {
  register: unknown[];
  claims: unknown[];
  results: Record<string, { output?: unknown; error?: string; instance_id?: string }>;
  heartbeats: string[];
}

let server: Server;
let base: string;
let rec: Recorded;
// Jobs the fake platform will hand out, oldest first.
let queue: Array<Record<string, unknown>>;
// When set, /register answers with this status instead of 200.
let registerStatus = 200;

before(async () => {
  server = createServer((req, res) => {
    let raw = "";
    req.on("data", (c) => (raw += c));
    req.on("end", () => {
      const body = raw ? JSON.parse(raw) : {};
      const url = req.url ?? "";
      const json = (status: number, payload: unknown) => {
        res.writeHead(status, { "Content-Type": "application/json" });
        res.end(JSON.stringify(payload));
      };

      if (url.endsWith("/register")) {
        rec.register.push(body);
        if (registerStatus !== 200) {
          return json(registerStatus, {
            error: { code: "CONFLICT", message: "cannot be weakened" },
          });
        }
        return json(200, {
          data: { pool_id: "p1", worker_id: "w1", registry: { created: ["x"] } },
        });
      }
      if (url.endsWith("/claim")) {
        rec.claims.push(body);
        const job = queue.shift();
        if (!job) {
          res.writeHead(204);
          return res.end();
        }
        return json(200, { data: job });
      }
      if (url.endsWith("/heartbeat")) {
        rec.heartbeats.push(url);
        res.writeHead(204);
        return res.end();
      }
      if (url.endsWith("/result")) {
        const id = url.split("/tool-jobs/")[1].split("/")[0];
        rec.results[id] = body;
        res.writeHead(204);
        return res.end();
      }
      json(404, { error: { code: "NOT_FOUND", message: url } });
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const addr = server.address();
  if (typeof addr === "object" && addr) base = `http://127.0.0.1:${addr.port}`;
});

after(() => server.close());

function reset() {
  rec = { register: [], claims: [], results: {}, heartbeats: [] };
  queue = [];
  registerStatus = 200;
}

/** Wait until `check` is true or the budget runs out. */
async function until(check: () => boolean, ms = 3000): Promise<void> {
  const deadline = Date.now() + ms;
  while (!check()) {
    if (Date.now() > deadline) throw new Error("timed out waiting for condition");
    await new Promise((r) => setTimeout(r, 10));
  }
}

test("registers its manifest, then executes a claimed job", async () => {
  reset();
  const seen: Array<Record<string, unknown>> = [];
  const getOrderStatus = tool({
    name: "get_order_status",
    sideEffect: "read_only",
    input: { order_id: "integer" },
    handler: (args, ctx) => {
      seen.push({ args, principal: ctx.principal, jobId: ctx.jobId });
      return { status: "in_transit" };
    },
  });

  queue.push({
    job_id: "job-1",
    tool: "get_order_status",
    args: { order_id: 12345 },
    principal: { tenant_id: "store-a" },
    attempt: 1,
    lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
  });

  const worker = runWorker({
    baseUrl: base,
    apiKey: "aif_test",
    orgId: ORG,
    pool: "acme",
    tools: [getOrderStatus],
  });
  await worker.ready;
  await until(() => rec.results["job-1"] !== undefined);
  await worker.stop();

  // The manifest carried the declared contract, not a guess.
  const manifest = rec.register[0] as { tools: Array<Record<string, unknown>> };
  assert.equal(manifest.tools[0].name, "get_order_status");
  assert.equal(manifest.tools[0].side_effect_class, "read_only");

  // The principal reached the handler — the D6 contract.
  assert.equal(seen.length, 1);
  assert.deepEqual(seen[0].principal, { tenant_id: "store-a" });
  assert.deepEqual(seen[0].args, { order_id: 12345 });
  assert.equal(seen[0].jobId, "job-1");

  assert.deepEqual(rec.results["job-1"].output, { status: "in_transit" });
  assert.equal(rec.results["job-1"].error, "");
});

test("a thrown handler is reported as an error, and the worker keeps running", async () => {
  reset();
  const boom = tool({
    name: "boom",
    sideEffect: "read_only",
    handler: () => {
      throw new Error("order service unreachable");
    },
  });
  const ok = tool({
    name: "ok",
    sideEffect: "read_only",
    handler: () => ({ fine: true }),
  });

  queue.push(
    { job_id: "job-a", tool: "boom", args: {}, attempt: 1, lease_expires_at: "" },
    { job_id: "job-b", tool: "ok", args: {}, attempt: 1, lease_expires_at: "" },
  );

  const worker = runWorker({
    baseUrl: base,
    apiKey: "aif_test",
    orgId: ORG,
    pool: "acme",
    tools: [boom, ok],
    onError: () => {}, // expected; keep the test output clean
  });
  await worker.ready;
  await until(() => rec.results["job-a"] && rec.results["job-b"] !== undefined);
  await worker.stop();

  assert.equal(rec.results["job-a"].error, "order service unreachable");
  // A failed tool must not take the worker down — the next job still ran.
  assert.deepEqual(rec.results["job-b"].output, { fine: true });
});

test("a refused manifest is fatal, not retried", async () => {
  reset();
  registerStatus = 409; // a fence violation (P-200 D2)
  const t = tool({ name: "t", sideEffect: "read_only", handler: () => ({}) });

  const worker = runWorker({
    baseUrl: base,
    apiKey: "aif_test",
    orgId: ORG,
    pool: "acme",
    tools: [t],
    onError: () => {},
  });

  await assert.rejects(worker.ready, /cannot be weakened/);
  await worker.done;
  // Retrying a 4xx would only hide the deploy bug.
  assert.equal(rec.register.length, 1);
  assert.equal(rec.claims.length, 0);
});

test("stop() drains an in-flight handler instead of abandoning it", async () => {
  reset();
  let finished = false;
  const slow = tool({
    name: "slow",
    sideEffect: "reversible_write",
    handler: async () => {
      await new Promise((r) => setTimeout(r, 150));
      finished = true;
      return { done: true };
    },
  });

  queue.push({ job_id: "job-slow", tool: "slow", args: {}, attempt: 1, lease_expires_at: "" });

  const worker = runWorker({
    baseUrl: base,
    apiKey: "aif_test",
    orgId: ORG,
    pool: "acme",
    tools: [slow],
  });
  await worker.ready;
  await until(() => rec.claims.length > 0);
  await worker.stop();

  // A write job abandoned mid-flight is exactly the case the platform refuses
  // to retry, so the shutdown path must let it finish and report.
  assert.equal(finished, true);
  assert.deepEqual(rec.results["job-slow"].output, { done: true });
});

test("a job for an unknown tool is reported rather than left hanging", async () => {
  reset();
  const t = tool({ name: "known", sideEffect: "read_only", handler: () => ({}) });
  queue.push({ job_id: "job-x", tool: "gone", args: {}, attempt: 1, lease_expires_at: "" });

  const worker = runWorker({
    baseUrl: base,
    apiKey: "aif_test",
    orgId: ORG,
    pool: "acme",
    tools: [t],
  });
  await worker.ready;
  await until(() => rec.results["job-x"] !== undefined);
  await worker.stop();

  assert.match(rec.results["job-x"].error ?? "", /not served by this worker/);
});

test("non-object handler results are wrapped, not rejected", async () => {
  reset();
  const rows = tool({
    name: "list_rows",
    sideEffect: "read_only",
    handler: () => [{ id: 1 }, { id: 2 }],
  });
  queue.push({ job_id: "job-r", tool: "list_rows", args: {}, attempt: 1, lease_expires_at: "" });

  const worker = runWorker({
    baseUrl: base,
    apiKey: "aif_test",
    orgId: ORG,
    pool: "acme",
    tools: [rows],
  });
  await worker.ready;
  await until(() => rec.results["job-r"] !== undefined);
  await worker.stop();

  assert.deepEqual(rec.results["job-r"].output, { items: [{ id: 1 }, { id: 2 }] });
});

test("duplicate tool names are refused at construction", () => {
  const a = tool({ name: "dup", sideEffect: "read_only", handler: () => ({}) });
  const b = tool({ name: "dup", sideEffect: "read_only", handler: () => ({}) });
  assert.throws(
    () =>
      runWorker({
        baseUrl: base,
        apiKey: "aif_test",
        orgId: ORG,
        pool: "acme",
        tools: [a, b],
      }),
    /duplicate tool name/,
  );
});
