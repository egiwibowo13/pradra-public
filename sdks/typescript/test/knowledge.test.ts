/**
 * The knowledge surface (P-203). These pin the three behaviours that are easy
 * to get wrong and expensive to notice: upsert must be idempotent across
 * deploys, a file must go up as multipart with its filename intact (the server
 * decides the format from the name AND the bytes), and search must not lose the
 * withheld-passage count.
 */
import assert from "node:assert/strict";
import { test } from "node:test";

import { Pradra } from "../src/client.ts";

interface Call {
  method: string;
  url: string;
  body: unknown;
  contentType?: string;
}

/** A fetch stub that records calls and replies from a scripted queue. */
function stubFetch(replies: Array<[number, unknown]>) {
  const calls: Call[] = [];
  let i = 0;
  const f = async (url: string | URL | Request, init?: RequestInit) => {
    const headers = (init?.headers ?? {}) as Record<string, string>;
    calls.push({
      method: init?.method ?? "GET",
      url: String(url),
      body: init?.body,
      contentType: headers["Content-Type"],
    });
    const [status, body] = replies[i++] ?? [200, {}];
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  };
  return { calls, fetch: f as unknown as typeof fetch };
}

const wsId = "11111111-1111-1111-1111-111111111111";

test("upsert returns the existing source instead of creating a second one", async () => {
  const { calls, fetch } = stubFetch([
    [200, { data: [{ id: "src-1", name: "Handbook" }] }],
  ]);
  const pradra = new Pradra({ baseUrl: "https://x", token: "t", fetch });
  const src = await pradra.knowledge.upsert({
    workspaceId: wsId,
    name: "Handbook",
    adapterId: "a",
  });
  assert.equal(src["id"], "src-1");
  // Exactly one call: the list. A create would have been a second source with
  // the same name and no way to tell which one a capability is bound to.
  assert.equal(calls.length, 1);
  assert.equal(calls[0].method, "GET");
});

test("upsert creates when the name is new", async () => {
  const { calls, fetch } = stubFetch([
    [200, { data: [{ id: "src-1", name: "Other" }] }],
    [201, { data: { id: "src-2", name: "Handbook" } }],
  ]);
  const pradra = new Pradra({ baseUrl: "https://x", token: "t", fetch });
  const src = await pradra.knowledge.upsert({
    workspaceId: wsId,
    name: "Handbook",
    adapterId: "a",
  });
  assert.equal(src["id"], "src-2");
  assert.equal(calls.length, 2);
  assert.equal(calls[1].method, "POST");
});

test("a file is sent as multipart with its filename, not as a JSON string", async () => {
  const { calls, fetch } = stubFetch([[202, { data: { status: "ingesting" } }]]);
  const pradra = new Pradra({ baseUrl: "https://x", token: "t", fetch });
  await pradra.knowledge.ingest("src-1", {
    filename: "pump-sop.pdf",
    content: new Uint8Array([0x25, 0x50, 0x44, 0x46]), // "%PDF"
    contentType: "application/pdf",
  });
  const call = calls[0];
  assert.ok(call.body instanceof FormData, "file ingest must use FormData");
  // The SDK must NOT set Content-Type itself: the runtime adds the multipart
  // boundary, and a hand-set header would omit it and break the upload.
  assert.equal(call.contentType, undefined);
  const part = (call.body as FormData).get("file");
  assert.ok(part instanceof File || part instanceof Blob);
  assert.equal((part as File).name, "pump-sop.pdf");
});

test("text ingest still goes up as JSON", async () => {
  const { calls, fetch } = stubFetch([[202, { data: { status: "ingesting" } }]]);
  const pradra = new Pradra({ baseUrl: "https://x", token: "t", fetch });
  await pradra.knowledge.ingest("src-1", "plain text");
  assert.equal(calls[0].contentType, "application/json");
  assert.deepEqual(JSON.parse(calls[0].body as string), { content: "plain text" });
});

test("search surfaces citations and the withheld count", async () => {
  const { calls, fetch } = stubFetch([
    [
      200,
      {
        data: [
          {
            chunk_id: "c1",
            source_id: "src-1",
            source_version: 2,
            ordinal: 4,
            page: 7,
            citation: "[pump-sop.pdf - Page 7]",
            score: 0.81,
            match: "vector",
            content: "Close valve P-1042.",
          },
        ],
        meta: {
          source_id: "src-1",
          source_version: 2,
          title: "pump-sop.pdf",
          mode: "comprehensive",
          returned: 1,
          withheld_for_injection: 2,
        },
      },
    ],
  ]);
  const pradra = new Pradra({ baseUrl: "https://x", token: "t", fetch });
  const res = await pradra.knowledge.search("src-1", "valve P-1042", {
    mode: "comprehensive",
  });
  assert.equal(res.hits.length, 1);
  assert.equal(res.hits[0].citation, "[pump-sop.pdf - Page 7]");
  assert.equal(res.hits[0].page, 7);
  assert.equal(res.title, "pump-sop.pdf");
  // Dropping this would let a caller render a confident answer with no hint
  // that content was held back.
  assert.equal(res.withheldForInjection, 2);
  assert.deepEqual(JSON.parse(calls[0].body as string).mode, "comprehensive");
});
