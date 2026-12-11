/**
 * Offline streaming tests (P-205): a Node http server writes real SSE frames,
 * so the parser is asserted against the wire format rather than against itself.
 */
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import { after, before, test } from "node:test";

import { ApiError, Pradra } from "../src/index.ts";

type Recorded = { method: string; url: string; body: unknown; accept?: string };
const seen: Recorded[] = [];
let server: Server;
let base: string;

/** Write frames with deliberately awkward chunking so the parser is tested. */
function writeFrames(res: import("node:http").ServerResponse, frames: string[]) {
  res.writeHead(200, {
    "Content-Type": "text/event-stream",
    "Cache-Control": "no-cache",
    "X-Accel-Buffering": "no",
    "X-Pradra-Stream-Version": "1",
  });
  const whole = frames.join("");
  // Split mid-frame: a real stream never lines chunk boundaries up with frames.
  const cut = Math.floor(whole.length / 3);
  res.write(whole.slice(0, cut));
  res.write(whole.slice(cut));
  res.end();
}

const ev = (name: string, data: unknown) =>
  `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`;

before(async () => {
  server = createServer((req, res) => {
    let raw = "";
    req.on("data", (c) => (raw += c));
    req.on("end", () => {
      const body = raw ? JSON.parse(raw) : {};
      seen.push({
        method: req.method!,
        url: req.url!,
        body,
        accept: req.headers.accept,
      });
      const url = req.url!;
      if (url === "/api/v1/predict/cap-1/stream") {
        writeFrames(res, [
          ": keep-alive\n\n",
          ev("state", { phase: "generating" }),
          ev("delta", { text: "Hel" }),
          ev("delta", { text: "lo" }),
          ev("done", {
            capability_id: "cap-1",
            usage: { input_tokens: 3, output_tokens: 4 },
            cost_usd: 0.01,
          }),
        ]);
      } else if (url === "/api/v1/predict/broke/stream") {
        writeFrames(res, [
          ev("error", {
            code: "RATE_LIMITED",
            message: "monthly budget exhausted",
            request_id: "req_1",
          }),
        ]);
      } else if (url === "/api/v1/predict/gone/stream") {
        res.writeHead(404, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            error: { code: "NOT_FOUND", message: "no active deployment" },
          }),
        );
      } else if (url === "/api/v1/agents/cap-2/runs/stream") {
        writeFrames(res, [
          ev("state", { phase: "calling_tool" }),
          ev("tool_call", { tool: "lookup_order" }),
          ev("tool_result", {
            tool: "lookup_order",
            is_error: false,
            duration_ms: 12,
          }),
          ev("approval_required", {
            run_id: "run-1",
            step_id: "step-1",
            tool: "refund",
            args: { order_id: 12345 },
          }),
        ]);
      } else if (url === "/api/v1/predict/newer/stream") {
        writeFrames(res, [ev("invented_later", { hello: "world" })]);
      } else {
        res.writeHead(404).end();
      }
    });
  });
  await new Promise<void>((r) => server.listen(0, r));
  const addr = server.address();
  base = `http://127.0.0.1:${typeof addr === "object" && addr ? addr.port : 0}`;
});

after(() => server.close());

test("predictStream yields deltas in order and a terminal done", async () => {
  const pradra = new Pradra({ baseUrl: base, apiKey: "aif_x.y" });
  const kinds: string[] = [];
  let text = "";
  let cost: number | undefined;
  for await (const e of pradra.predictStream("cap-1", { q: "hi" })) {
    kinds.push(e.type);
    if (e.type === "delta") text += e.text;
    if (e.type === "done") cost = e.cost_usd;
  }
  assert.deepEqual(kinds, ["state", "delta", "delta", "done"]);
  // Frames were split mid-chunk and a keep-alive comment came first; neither may
  // reach the caller as text or lose a delta.
  assert.equal(text, "Hello");
  assert.equal(cost, 0.01);
  const req = seen.find((s) => s.url === "/api/v1/predict/cap-1/stream")!;
  assert.equal(req.accept, "text/event-stream");
  assert.deepEqual(req.body, { inputs: { q: "hi" } });
});

test("a terminal error event is yielded, not thrown", async () => {
  // By the time an error event arrives the caller may already have rendered
  // text; throwing would discard it along with the reason.
  const pradra = new Pradra({ baseUrl: base, apiKey: "k" });
  const events = [];
  for await (const e of pradra.predictStream("broke", {})) events.push(e);
  assert.equal(events.length, 1);
  assert.equal(events[0].type, "error");
  assert.equal((events[0] as { code: string }).code, "RATE_LIMITED");
});

test("a stream that never opened throws the usual ApiError", async () => {
  const pradra = new Pradra({ baseUrl: base, apiKey: "k" });
  await assert.rejects(
    async () => {
      for await (const _ of pradra.predictStream("gone", {})) {
        /* unreachable */
      }
    },
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal((err as ApiError).status, 404);
      return true;
    },
  );
});

test("agents.stream reports progress and the parked approval", async () => {
  const pradra = new Pradra({ baseUrl: base, apiKey: "k" });
  const kinds: string[] = [];
  let stepId = "";
  for await (const e of pradra.agents.stream("cap-2", {
    goal: { objective: "refund it" },
    principal: { tenant_id: "store-a" },
  })) {
    kinds.push(e.type);
    if (e.type === "approval_required") stepId = e.step_id;
  }
  assert.deepEqual(kinds, [
    "state",
    "tool_call",
    "tool_result",
    "approval_required",
  ]);
  assert.equal(stepId, "step-1");
  const req = seen.find((s) => s.url === "/api/v1/agents/cap-2/runs/stream")!;
  assert.deepEqual(req.body, {
    goal: { objective: "refund it" },
    principal: { tenant_id: "store-a" },
  });
});

test("an unknown event is surfaced, not swallowed", async () => {
  // Events are additive within a stream version; dropping one would make a
  // newer platform look like a broken one.
  const pradra = new Pradra({ baseUrl: base, apiKey: "k" });
  const events = [];
  for await (const e of pradra.predictStream("newer", {})) events.push(e);
  assert.equal(events.length, 1);
  assert.equal(events[0].type, "invented_later");
});

test("breaking out of the loop hangs up", async () => {
  const pradra = new Pradra({ baseUrl: base, apiKey: "k" });
  const seenTypes: string[] = [];
  for await (const e of pradra.predictStream("cap-1", {})) {
    seenTypes.push(e.type);
    if (e.type === "delta") break; // stop paying for text nobody reads
  }
  assert.deepEqual(seenTypes, ["state", "delta"]);
});
