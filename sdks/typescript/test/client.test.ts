/**
 * Offline SDK tests: a Node http server stands in for the API.
 *
 * Satisfies the P-087 acceptance line "basic call SDK succeeds" without a live
 * backend. Run with `npm test` (uses node --test). Types are stripped at run
 * time (Node >=22), so no build step is needed to test.
 */
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import { after, before, test } from "node:test";

import { ApiError, Client } from "../src/index.ts";

const recorded: Record<string, { auth?: string; body: unknown }> = {};
let server: Server;
let base: string;

before(async () => {
  server = createServer((req, res) => {
    let raw = "";
    req.on("data", (c) => (raw += c));
    req.on("end", () => {
      const body = raw ? JSON.parse(raw) : {};
      recorded[req.url!] = { auth: req.headers.authorization, body };
      const send = (status: number, obj: unknown) => {
        res.writeHead(status, { "Content-Type": "application/json" });
        res.end(JSON.stringify(obj));
      };
      if (req.url === "/api/v1/auth/login") {
        send(200, {
          access_token: "acc-123",
          refresh_token: "ref-456",
          token_type: "Bearer",
          expires_in: 900,
          user: { id: "u1", email: body.email },
        });
      } else if (req.url === "/api/v1/predict/cap-key") {
        send(200, {
          data: { capability_id: "cap-uuid", outputs: { prediction: "yes" } },
        });
      } else if (req.url === "/api/v1/predict/bad") {
        send(422, {
          error: {
            code: "VALIDATION_FAILED",
            message: "field 'age' is required",
            request_id: "req_abc",
            details: [{ field: "age", issue: "required" }],
          },
        });
      } else {
        send(404, { error: { code: "NOT_FOUND", message: "nope" } });
      }
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const addr = server.address();
  base = `http://127.0.0.1:${typeof addr === "object" && addr ? addr.port : 0}`;
});

after(() => server.close());

test("login stores token", async () => {
  const c = new Client({ baseUrl: base });
  const pair = await c.login("you@example.com", "pw");
  assert.equal(pair.access_token, "acc-123");
  assert.equal(pair.user.email, "you@example.com");
  // subsequent predict must carry the stored token
  await c.predict("cap-key", {});
  assert.equal(recorded["/api/v1/predict/cap-key"].auth, "Bearer acc-123");
});

test("predict sends bearer + inputs and parses outputs", async () => {
  const c = new Client({ baseUrl: base, token: "my-token" });
  const result = await c.predict("cap-key", { age: 30, income: 50000 });
  assert.equal(result.capability_id, "cap-uuid");
  assert.equal(result.outputs.prediction, "yes");
  const rec = recorded["/api/v1/predict/cap-key"];
  assert.equal(rec.auth, "Bearer my-token");
  assert.deepEqual(rec.body, { inputs: { age: 30, income: 50000 } });
});

test("api token uses same bearer header", async () => {
  const c = new Client({ baseUrl: base, token: "aif_ab12cd34.deadbeef" });
  await c.predict("cap-key", {});
  assert.ok(recorded["/api/v1/predict/cap-key"].auth?.startsWith("Bearer aif_"));
});

test("error envelope raises ApiError", async () => {
  const c = new Client({ baseUrl: base, token: "t" });
  await assert.rejects(
    () => c.predict("bad", {}),
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.status, 422);
      assert.equal(err.code, "VALIDATION_FAILED");
      assert.equal(err.requestId, "req_abc");
      assert.deepEqual(err.details, [{ field: "age", issue: "required" }]);
      return true;
    },
  );
});
