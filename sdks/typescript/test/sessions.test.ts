/**
 * Offline session tests (P-204): a Node http server stands in for the API, so the
 * wire contract `pradra.sessions.*` speaks is asserted without a live backend.
 */
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import { after, before, test } from "node:test";

import { Pradra } from "../src/index.ts";

type Recorded = { method: string; url: string; body: unknown };
const seen: Recorded[] = [];
let server: Server;
let base: string;

const SESSION = {
  id: "sess-1",
  capability_id: "cap-1",
  org_id: "org-1",
  workspace_id: "ws-1",
  external_ref: "shopper_991",
  principal: { tenant_id: "store-a" },
  title: "Where is order 12345?",
  status: "active",
  message_count: 2,
};

before(async () => {
  server = createServer((req, res) => {
    let raw = "";
    req.on("data", (c) => (raw += c));
    req.on("end", () => {
      const body = raw ? JSON.parse(raw) : {};
      seen.push({ method: req.method!, url: req.url!, body });
      const send = (status: number, obj?: unknown) => {
        if (obj === undefined) {
          res.writeHead(status);
          res.end();
          return;
        }
        res.writeHead(status, { "Content-Type": "application/json" });
        res.end(JSON.stringify(obj));
      };
      const url = req.url!;
      if (url === "/api/v1/sessions" && req.method === "POST") {
        send(201, { data: SESSION });
      } else if (url.startsWith("/api/v1/sessions?")) {
        send(200, { data: [SESSION] });
      } else if (url === "/api/v1/sessions/sess-1/messages" && req.method === "POST") {
        send(200, {
          data: {
            session_id: "sess-1",
            outputs: { answer: "It shipped yesterday." },
            status: "succeeded",
          },
        });
      } else if (url === "/api/v1/sessions/sess-1/messages") {
        send(200, {
          data: [
            { id: "m1", session_id: "sess-1", seq: 1, role: "user", content: "hi", created_at: "2026-07-30T00:00:00Z" },
            {
              id: "m2", session_id: "sess-1", seq: 2, role: "assistant",
              content: "three open orders",
              tool_digest: { list_orders: { count: 3 } },
              created_at: "2026-07-30T00:00:01Z",
            },
          ],
        });
      } else if (url === "/api/v1/sessions/sess-1" && req.method === "PATCH") {
        send(200, { data: { ...SESSION, title: (body as { title: string }).title } });
      } else if (url === "/api/v1/sessions/sess-1" && req.method === "DELETE") {
        send(204);
      } else if (url === "/api/v1/sessions/sess-1") {
        send(200, { data: SESSION });
      } else if (url === "/api/v1/predict/cap-1") {
        send(200, { data: { capability_id: "cap-1", outputs: { answer: "ok" } } });
      } else if (url === "/api/v1/capabilities/cap-agent/agent-runs") {
        send(202, { data: { id: "run-1", capability_id: "cap-agent", status: "queued", goal: {}, turns: 0, cost_usd: 0 } });
      } else {
        send(404, { error: { code: "NOT_FOUND", message: "no route", request_id: "req_x" } });
      }
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", () => r()));
  const addr = server.address();
  base = `http://127.0.0.1:${typeof addr === "object" && addr ? addr.port : 0}`;
});

after(() => server.close());

function client() {
  return new Pradra({ baseUrl: base, apiKey: "aif_deadbeef.cafe" });
}

function lastCall(method: string, urlFragment: string): Recorded {
  const hit = [...seen].reverse().find((r) => r.method === method && r.url.includes(urlFragment));
  assert.ok(hit, `no ${method} call matching ${urlFragment}`);
  return hit!;
}

test("create sends the product's own end-user ref and the stamped principal", async () => {
  const sess = await client().sessions.create({
    capabilityId: "cap-1",
    externalRef: "shopper_991",
    principal: { tenant_id: "store-a" },
  });
  assert.equal(sess.id, "sess-1");

  const call = lastCall("POST", "/api/v1/sessions");
  const body = call.body as Record<string, unknown>;
  // snake_case on the wire (docs/22), camelCase in the SDK.
  assert.equal(body.capability_id, "cap-1");
  assert.equal(body.external_ref, "shopper_991");
  assert.deepEqual(body.principal, { tenant_id: "store-a" });
});

test("send posts one turn and returns the answer", async () => {
  const turn = await client().sessions.send("sess-1", { message: "where is order 12345" });
  assert.equal(turn.status, "succeeded");
  assert.equal((turn.outputs as { answer: string }).answer, "It shipped yesterday.");

  const call = lastCall("POST", "/sessions/sess-1/messages");
  // The turn body is the same { inputs } shape /predict takes, so a chat client
  // and a stateless client speak one contract.
  assert.deepEqual(call.body, { inputs: { message: "where is order 12345" } });
});

test("messages returns the transcript including the tool digest", async () => {
  const msgs = await client().sessions.messages("sess-1");
  assert.equal(msgs.length, 2);
  assert.equal(msgs[0].seq, 1);
  // The digest is what lets a follow-up ask about data that never appeared in
  // the prose answer.
  assert.deepEqual(msgs[1].tool_digest, { list_orders: { count: 3 } });
});

test("update has no way to send a principal", async () => {
  const sess = await client().sessions.update("sess-1", { title: "renamed" });
  assert.equal(sess.title, "renamed");
  const body = lastCall("PATCH", "/sessions/sess-1").body as Record<string, unknown>;
  assert.deepEqual(Object.keys(body), ["title"]);
  assert.ok(!("principal" in body), "the update path must not carry a principal");
});

test("list passes the filters as query parameters", async () => {
  const out = await client().sessions.list({ capabilityId: "cap-1", externalRef: "shopper_991" });
  assert.equal(out.length, 1);
  const call = lastCall("GET", "/api/v1/sessions?");
  assert.match(call.url, /capability_id=cap-1/);
  assert.match(call.url, /external_ref=shopper_991/);
});

test("delete succeeds on a 204 with no body", async () => {
  await client().sessions.delete("sess-1");
  assert.equal(lastCall("DELETE", "/sessions/sess-1").method, "DELETE");
});

test("predict without a sessionId sends the pre-P-204 body exactly", async () => {
  await client().predict("cap-1", { age: 30 });
  const body = lastCall("POST", "/api/v1/predict/cap-1").body as Record<string, unknown>;
  assert.deepEqual(body, { inputs: { age: 30 } });
  assert.ok(!("session_id" in body), "a stateless predict must not carry a session_id key");
});

test("predict with a sessionId adds session_id and nothing else", async () => {
  await client().predict("cap-1", { age: 30 }, { sessionId: "sess-1" });
  const body = lastCall("POST", "/api/v1/predict/cap-1").body as Record<string, unknown>;
  assert.deepEqual(body, { inputs: { age: 30 }, session_id: "sess-1" });
});

test("agents.run forwards sessionId so the run inherits the session principal", async () => {
  await client().agents.run("cap-agent", { goal: { objective: "x" }, sessionId: "sess-1" });
  const body = lastCall("POST", "/capabilities/cap-agent/agent-runs").body as Record<string, unknown>;
  assert.equal(body.session_id, "sess-1");
  // No principal alongside a session: the server refuses that, so the SDK must
  // not invent one.
  assert.equal(body.principal, undefined);
});
