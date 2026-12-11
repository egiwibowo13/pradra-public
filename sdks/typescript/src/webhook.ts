/**
 * Webhook transport (P-206) — the second way a tool call reaches your code.
 *
 * `runWorker()` dials Pradra and waits; this mounts an endpoint and lets Pradra
 * dial you. Same tool definitions, same gates, same trace: which one you use is
 * configuration, not a rewrite. Pick the worker when you have no public ingress
 * (a laptop, a private VPC, a NAT'd box) and this when you already do.
 *
 * Three things this file is responsible for, and each is a real attack if
 * skipped:
 *
 *  1. VERIFYING THE SIGNATURE. Your endpoint is public. Without verification
 *     anyone who learns the URL can invoke your business code with arguments
 *     of their choosing.
 *  2. REJECTING OLD REQUESTS. A signature alone is replayable forever, so the
 *     timestamp is inside the signed string and requests outside the tolerance
 *     window are refused.
 *  3. REJECTING REPLAYED CALL IDS. Inside the window, the same signed bytes
 *     could still be sent twice. The call id is the idempotency key: seen once,
 *     never executed again.
 */

import type { RegisteredTool, ToolContext } from "./tool.ts";

/** Headers Pradra sends. Lower-cased, as every runtime normalizes them. */
export const SIGNATURE_HEADER = "x-pradra-signature";
export const TIMESTAMP_HEADER = "x-pradra-timestamp";
export const CALL_ID_HEADER = "x-pradra-call-id";
export const TOOL_HEADER = "x-pradra-tool";
export const ATTEMPT_HEADER = "x-pradra-attempt";

/** Signature scheme version, prefixing the digest as `v1=<hex>`. */
export const SIGNATURE_VERSION = "v1";

/** Default clock tolerance. Five minutes each way covers ordinary drift. */
export const DEFAULT_TOLERANCE_SECONDS = 300;

/** The request body Pradra posts. */
export interface WebhookCall {
  call_id: string;
  tool: string;
  args: Record<string, unknown>;
  principal?: Record<string, unknown>;
  run_id?: string;
  attempt: number;
}

export interface MountToolsOptions {
  /** The tools this endpoint serves, from `tool()`. */
  tools: RegisteredTool[];
  /**
   * The signing secret — the same value stored in Pradra's secret store and
   * referenced by the tool's `backing_ref.secret_id`.
   */
  secret: string;
  /** Clock tolerance in seconds (default 300). */
  toleranceSeconds?: number;
  /**
   * How many recent call ids to remember for replay rejection. The window only
   * needs to outlive the clock tolerance, so a few thousand is generous.
   */
  replayCacheSize?: number;
  /** Path to mount on, for the framework adapters (default `/pradra/tools`). */
  path?: string;
  /** Injectable clock, for tests. */
  now?: () => number;
}

/** What the handler answers with. */
export interface WebhookResult {
  status: number;
  body: { result?: Record<string, unknown>; error?: string };
}

/**
 * Verify a signature in constant time.
 *
 * Constant time matters: a comparison that stops at the first wrong byte leaks
 * how much of a guess was right, and a signature can then be recovered one byte
 * at a time by measuring the difference.
 *
 * Web Crypto, not `node:crypto`: this SDK is dependency-free and runs wherever
 * `fetch` does — Node 18+, Deno, Bun, Cloudflare Workers, the browser. Reaching
 * for a Node builtin here would make the webhook transport Node-only for no
 * reason.
 */
export async function verifySignature(
  secret: string,
  timestamp: string,
  callId: string,
  rawBody: string,
  signature: string,
): Promise<boolean> {
  const expected = `${SIGNATURE_VERSION}=${await signPayload(secret, timestamp, callId, rawBody)}`;
  return constantTimeEqual(expected, signature ?? "");
}

/** Compute the digest over `<timestamp>.<call_id>.<body>`. */
export async function signPayload(
  secret: string,
  timestamp: string,
  callId: string,
  rawBody: string,
): Promise<string> {
  const enc = new TextEncoder();
  const key = await crypto.subtle.importKey(
    "raw",
    enc.encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const mac = await crypto.subtle.sign(
    "HMAC",
    key,
    enc.encode(`${timestamp}.${callId}.${rawBody}`),
  );
  return [...new Uint8Array(mac)]
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

function constantTimeEqual(a: string, b: string): boolean {
  // Length is compared first and unavoidably leaks; the digest length is fixed
  // and public, so that leaks nothing an attacker did not already know.
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) {
    diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  }
  return diff === 0;
}

/** Bounded set of recently-seen call ids, oldest evicted first. */
class ReplayGuard {
  private readonly seen = new Set<string>();
  private readonly limit: number;

  // A plain assignment rather than a parameter property: this SDK is consumed
  // as .ts by runtimes that only STRIP types, and a parameter property is real
  // emitted code, not a type annotation.
  constructor(limit: number) {
    this.limit = limit;
  }

  /** Returns false when the id was already used. */
  admit(callId: string): boolean {
    if (this.seen.has(callId)) return false;
    this.seen.add(callId);
    if (this.seen.size > this.limit) {
      // Sets iterate in insertion order, so the first key is the oldest.
      const oldest = this.seen.values().next().value;
      if (oldest !== undefined) this.seen.delete(oldest);
    }
    return true;
  }
}

/**
 * Build the transport-agnostic handler: raw body plus headers in, status and
 * body out.
 *
 * It takes the RAW body string, not a parsed object, because the signature
 * covers the exact bytes Pradra sent. Re-serializing a parsed body changes key
 * order and whitespace, and the signature stops matching — which is the single
 * most common way a webhook integration fails for reasons nobody can see.
 */
export function createToolHandler(opts: MountToolsOptions) {
  const byName = new Map(opts.tools.map((t) => [t.name, t]));
  const tolerance = opts.toleranceSeconds ?? DEFAULT_TOLERANCE_SECONDS;
  const guard = new ReplayGuard(opts.replayCacheSize ?? 4096);
  const now = opts.now ?? (() => Date.now());
  if (!opts.secret) {
    throw new Error("mountTools: a signing secret is required");
  }

  return async function handle(
    rawBody: string,
    headers: Record<string, string | string[] | undefined>,
  ): Promise<WebhookResult> {
    const header = (name: string): string => {
      const v = headers[name] ?? headers[name.toLowerCase()];
      return Array.isArray(v) ? (v[0] ?? "") : (v ?? "");
    };
    const timestamp = header(TIMESTAMP_HEADER);
    const callId = header(CALL_ID_HEADER);
    const signature = header(SIGNATURE_HEADER);

    if (!timestamp || !callId || !signature) {
      return { status: 401, body: { error: "missing signature headers" } };
    }
    // The window is checked BEFORE the signature so a flood of old requests
    // costs a comparison of two integers rather than an HMAC each.
    const skew = Math.abs(Math.floor(now() / 1000) - Number(timestamp));
    if (!Number.isFinite(skew) || skew > tolerance) {
      return { status: 401, body: { error: "timestamp outside tolerance" } };
    }
    if (!(await verifySignature(opts.secret, timestamp, callId, rawBody, signature))) {
      return { status: 401, body: { error: "invalid signature" } };
    }
    if (!guard.admit(callId)) {
      // Deliberately an error, not a cached success: this SDK does not hold your
      // previous result, and answering "ok" to a call it never ran would be a
      // lie the platform records as an observation.
      return { status: 409, body: { error: "replayed call id" } };
    }

    let call: WebhookCall;
    try {
      call = JSON.parse(rawBody) as WebhookCall;
    } catch {
      return { status: 400, body: { error: "invalid JSON body" } };
    }
    const registered = byName.get(call.tool);
    if (!registered) {
      return { status: 404, body: { error: `tool ${call.tool} is not served here` } };
    }

    const ctx: ToolContext = {
      // Named jobId, not callId: a handler written for the worker transport
      // must work here unchanged, and it uses ctx.jobId as its idempotency key.
      jobId: call.call_id,
      runId: call.run_id,
      attempt: call.attempt ?? 1,
      principal: (call.principal ?? {}) as Record<string, unknown>,
      signal: new AbortController().signal,
    };
    try {
      const out = await registered.handler(call.args ?? {}, ctx as ToolContext<never>);
      return { status: 200, body: { result: toResult(out) } };
    } catch (err) {
      // Only the MESSAGE crosses the wire — a stack trace would end up in an
      // agent's trace and, from there, potentially in a model's context.
      return {
        status: 200,
        body: { error: err instanceof Error ? err.message : String(err) },
      };
    }
  };
}

function toResult(out: unknown): Record<string, unknown> {
  if (out === null || out === undefined) return {};
  if (typeof out === "object" && !Array.isArray(out)) {
    return out as Record<string, unknown>;
  }
  // A scalar or array still has to arrive as an object, because a tool result
  // is a contract-shaped map on the platform side.
  return { result: out };
}

/**
 * A Web-standard `fetch` handler: works with Next.js route handlers, Hono, Bun,
 * Deno and Cloudflare Workers.
 *
 * ```ts
 * export const POST = createWebhookHandler({ tools, secret: process.env.PRADRA_WEBHOOK_SECRET! });
 * ```
 */
export function createWebhookHandler(opts: MountToolsOptions) {
  const handle = createToolHandler(opts);
  return async function (request: Request): Promise<Response> {
    const raw = await request.text();
    const headers: Record<string, string> = {};
    request.headers.forEach((v, k) => {
      headers[k.toLowerCase()] = v;
    });
    const out = await handle(raw, headers);
    return new Response(JSON.stringify(out.body), {
      status: out.status,
      headers: { "Content-Type": "application/json" },
    });
  };
}

/** The minimum an Express-like app must provide. */
export interface ExpressLikeApp {
  post(path: string, ...handlers: unknown[]): unknown;
}

/**
 * Mount the endpoint on an Express-style app (Express, Fastify's express
 * adapter, a NestJS underlying instance).
 *
 * ```ts
 * mountTools(app, { tools, secret: process.env.PRADRA_WEBHOOK_SECRET! });
 * ```
 *
 * It reads the request stream itself and does NOT use `express.json()`. That is
 * not a preference: a JSON body parser gives you a parsed object, and
 * re-serializing it changes the bytes the signature was computed over. Mount
 * this BEFORE any body parser, or exclude this path from one.
 */
export function mountTools(app: ExpressLikeApp, opts: MountToolsOptions): void {
  const handle = createToolHandler(opts);
  const path = opts.path ?? "/pradra/tools";

  app.post(path, async (req: NodeRequestLike, res: NodeResponseLike) => {
    let raw = "";
    try {
      raw = await readBody(req);
    } catch (err) {
      res.statusCode = 400;
      res.setHeader("Content-Type", "application/json");
      res.end(JSON.stringify({ error: `could not read body: ${String(err)}` }));
      return;
    }
    const out = await handle(raw, req.headers ?? {});
    res.statusCode = out.status;
    res.setHeader("Content-Type", "application/json");
    res.end(JSON.stringify(out.body));
  });
}

interface NodeRequestLike {
  headers?: Record<string, string | string[] | undefined>;
  /** Present when a body parser already consumed the stream. */
  rawBody?: string | Uint8Array;
  body?: unknown;
  on?(event: string, cb: (chunk?: unknown) => void): unknown;
  setEncoding?(enc: string): unknown;
}

interface NodeResponseLike {
  statusCode: number;
  setHeader(name: string, value: string): unknown;
  end(body?: string): unknown;
}

function readBody(req: NodeRequestLike): Promise<string> {
  // If a parser already ran and preserved the raw bytes (express.raw, or
  // `verify:` capturing rawBody), use them — they are what was signed.
  if (typeof req.rawBody === "string") return Promise.resolve(req.rawBody);
  if (req.rawBody instanceof Uint8Array) {
    return Promise.resolve(new TextDecoder().decode(req.rawBody));
  }
  if (req.body instanceof Uint8Array) {
    return Promise.resolve(new TextDecoder().decode(req.body));
  }
  if (typeof req.on !== "function") {
    return Promise.reject(
      new Error(
        "no raw body available: mount before express.json(), or use express.raw({ type: 'application/json' })",
      ),
    );
  }
  return new Promise<string>((resolve, reject) => {
    let data = "";
    req.setEncoding?.("utf8");
    req.on!("data", (chunk?: unknown) => {
      data += String(chunk ?? "");
    });
    req.on!("end", () => resolve(data));
    req.on!("error", (err?: unknown) => reject(err));
  });
}
