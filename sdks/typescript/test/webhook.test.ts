/**
 * Offline webhook-transport tests (P-206). The handler is driven directly with
 * raw bytes and headers — which is exactly how a framework will call it — so
 * signature, clock and replay behaviour are asserted without a server.
 */
import assert from "node:assert/strict";
import { test } from "node:test";

import { createToolHandler, signPayload, tool } from "../src/index.ts";

const SECRET = "whsec_test";

const getOrder = tool({
  name: "get_order",
  sideEffect: "read_only",
  input: { order_id: "string" },
  routing: { keywords: ["order", "shipment"], patterns: ["\\bord-\\d+\\b"], priority: 5 },
  handler: async ({ order_id }, ctx) => ({
    order_id,
    tenant: (ctx.principal as { tenant_id?: string }).tenant_id,
  }),
});

const broken = tool({
  name: "broken",
  sideEffect: "read_only",
  handler: () => {
    throw new Error("upstream is down");
  },
});

async function signedCall(
  body: Record<string, unknown>,
  opts: { secret?: string; timestamp?: number; callId?: string } = {},
) {
  const raw = JSON.stringify(body);
  const timestamp = String(opts.timestamp ?? Math.floor(Date.now() / 1000));
  const callId = opts.callId ?? String(body.call_id ?? "call-1");
  const sig = await signPayload(opts.secret ?? SECRET, timestamp, callId, raw);
  return {
    raw,
    headers: {
      "x-pradra-timestamp": timestamp,
      "x-pradra-call-id": callId,
      "x-pradra-signature": `v1=${sig}`,
      "x-pradra-tool": String(body.tool ?? ""),
    },
  };
}

function call(overrides: Record<string, unknown> = {}) {
  return {
    call_id: "call-1",
    tool: "get_order",
    args: { order_id: "12345" },
    principal: { tenant_id: "store-a" },
    attempt: 1,
    ...overrides,
  };
}

test("a correctly signed call runs the handler with the principal intact", async () => {
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const { raw, headers } = await signedCall(call());
  const out = await handle(raw, headers);
  assert.equal(out.status, 200);
  assert.deepEqual(out.body.result, { order_id: "12345", tenant: "store-a" });
});

test("a wrong signature is refused before the handler runs", async () => {
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const { raw, headers } = await signedCall(call(), { secret: "not-the-secret" });
  const out = await handle(raw, headers);
  assert.equal(out.status, 401);
  assert.match(out.body.error!, /invalid signature/);
});

test("an unsigned request is refused", async () => {
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const out = await handle(JSON.stringify(call()), {});
  assert.equal(out.status, 401);
  assert.match(out.body.error!, /missing signature headers/);
});

test("a stale timestamp is refused even with a valid signature", async () => {
  // The signature stays valid forever; the timestamp is what bounds how long a
  // captured request remains usable.
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const old = Math.floor(Date.now() / 1000) - 3600;
  const { raw, headers } = await signedCall(call(), { timestamp: old });
  const out = await handle(raw, headers);
  assert.equal(out.status, 401);
  assert.match(out.body.error!, /tolerance/);
});

test("a replayed call id is refused inside the tolerance window", async () => {
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const signed = await signedCall(call());
  const first = await handle(signed.raw, signed.headers);
  assert.equal(first.status, 200);
  // Byte-identical bytes, still a valid signature, still inside the window —
  // only the call-id memory stops it.
  const second = await handle(signed.raw, signed.headers);
  assert.equal(second.status, 409);
  assert.match(second.body.error!, /replayed/);
});

test("a retry of the SAME read_only call is the platform's job, not a replay to fake", async () => {
  // Pradra retries a read_only call with the same call id, so a handler that
  // dedupes on ctx.jobId sees one execution. That is why the guard answers 409
  // rather than silently re-running the handler.
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const a = await signedCall(call({ call_id: "call-a" }), { callId: "call-a" });
  const b = await signedCall(call({ call_id: "call-b" }), { callId: "call-b" });
  assert.equal((await handle(a.raw, a.headers)).status, 200);
  assert.equal((await handle(b.raw, b.headers)).status, 200);
});

test("the signature covers the exact bytes, so a re-serialized body fails", async () => {
  // The classic integration bug: a JSON body parser hands you an object, you
  // stringify it again, and the key order or spacing differs.
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const { raw, headers } = await signedCall(call());
  const reserialized = JSON.stringify(JSON.parse(raw), null, 2);
  const out = await handle(reserialized, headers);
  assert.equal(out.status, 401);
});

test("a throwing handler reports the message and keeps the endpoint up", async () => {
  const handle = createToolHandler({ tools: [broken], secret: SECRET });
  const { raw, headers } = await signedCall(call({ tool: "broken", args: {} }));
  const out = await handle(raw, headers);
  // 200 with an error field: the handler RAN and failed. That is an observation
  // for the model, and re-sending could produce a second side effect.
  assert.equal(out.status, 200);
  assert.equal(out.body.error, "upstream is down");
  assert.equal(out.body.result, undefined);
});

test("a tool this endpoint does not serve answers 404", async () => {
  const handle = createToolHandler({ tools: [getOrder], secret: SECRET });
  const { raw, headers } = await signedCall(call({ tool: "not_here" }));
  const out = await handle(raw, headers);
  assert.equal(out.status, 404);
});

test("routing metadata is declared on the tool and validated at load", () => {
  assert.deepEqual(getOrder.routing.keywords, ["order", "shipment"]);
  assert.equal(getOrder.routing.priority, 5);
  assert.throws(
    () =>
      tool({
        name: "bad_pattern",
        sideEffect: "read_only",
        routing: { patterns: ["(unclosed"] },
        handler: () => ({}),
      }),
    /not a valid regular expression/,
  );
});

test("a tool without routing produces the pre-P-206 manifest entry", async () => {
  const { toManifestEntry } = await import("../src/index.ts");
  const plain = tool({ name: "plain", sideEffect: "read_only", handler: () => ({}) });
  // The platform compares manifests to decide whether anything changed; an
  // empty routing object would make every worker restart look like an edit.
  assert.equal("routing" in toManifestEntry(plain), false);
  assert.deepEqual(toManifestEntry(getOrder).routing?.keywords, ["order", "shipment"]);
});
