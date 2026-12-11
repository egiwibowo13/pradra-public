/**
 * The worker runtime (P-201).
 *
 * Your process connects OUTBOUND to Pradra and waits. Nothing about your
 * deployment has to change: no inbound port, no public hostname, no ingress
 * rule. That is what lets the same code run on a laptop, inside a private VPC,
 * and on a NAT'd self-host box.
 *
 * ```ts
 * const worker = runWorker({
 *   baseUrl, apiKey, orgId, pool: "ecommerce-prod",
 *   tools: [getOrderStatus, issueRefund],
 * });
 * process.on("SIGTERM", () => worker.stop());
 * ```
 */

import { type ApiError, HttpClient } from "./http.ts";
import {
  type RegisteredTool,
  type ToolContext,
  toManifestEntry,
} from "./tool.ts";

/** What the platform hands a worker when it claims a job. */
interface ClaimedJob {
  job_id: string;
  tool: string;
  args: Record<string, unknown>;
  principal?: Record<string, unknown>;
  run_id?: string;
  attempt: number;
  lease_expires_at: string;
}

/** Result of the registration handshake. */
export interface RegisterResult {
  pool_id: string;
  worker_id: string;
  registry?: {
    created?: string[];
    updated?: string[];
    disabled?: string[];
    unchanged?: string[];
    descriptors?: string[];
  };
}

/**
 * One screen of YOUR product, described so the assistant knows what the user is
 * looking at (P-206).
 *
 * The first question asked on a record page is almost always about that record.
 * Without this the assistant has to ask back — or guess a tool call from a
 * pronoun — and on a vague question it guesses wrong.
 *
 * Note what you do NOT send at request time: a label, a title, any prose. Only
 * `{ contextType, contextId, filters }`. Free text from a client would be text
 * injected into a prompt; the model learns the record's name from the DIGEST,
 * which came out of one of your tools.
 */
export interface AppContextDescriptor {
  /** Your own name for the screen ("order_detail"). */
  contextType: string;
  /** `entity` = one record (an id is expected); `list` = many rows (filters are). */
  scope: "entity" | "list";
  /**
   * Up to two tools that get a GUARANTEED slot in the selection budget, so on
   * an order page the order tools are offered whatever the wording. More than
   * two is refused: each guaranteed slot is taken from the scored ones.
   */
  pinnedTools?: string[];
  /**
   * A read_only tool that fetches the record, plus a DECLARATIVE argument
   * mapping — `$context_id` and `$filters.<name>` are substituted, anything
   * else is a literal. Declarative because the prefetch runs on Pradra's side:
   * a closure in your process cannot be called from there.
   *
   * It must be read_only. A write here would fire on every grounded turn
   * unasked, and a consequential one would park the run for approval before the
   * user finished their sentence.
   *
   * RE-READ THIS TOOL'S QUERY BEFORE YOU USE IT HERE. The prefetch sends an id
   * that came from your CLIENT straight into your database through this tool. A
   * handler that filters only by that id — instead of by `ctx.principal` as well
   * — turns a missing WHERE clause from a bug into a cross-tenant read.
   */
  prefetch?: {
    tool: string;
    args?: Record<string, unknown>;
    /**
     * A CURATED projection of that tool's output — dot paths with labels. Not a
     * slice of the raw result: a slice can cut mid-record and lets an audit
     * column crowd out the field that answers the question.
     */
    digest: Array<{ path: string; label?: string }>;
    /** Character ceiling on the rendered digest. Default 800. */
    maxChars?: number;
  };
}

export interface WorkerOptions {
  baseUrl: string;
  /** A JWT or an API token (`aif_…`). */
  apiKey: string;
  /** The organization that owns the pool. */
  orgId: string;
  /** Pool name — the same string an external tool's `backing_ref.pool` carries. */
  pool: string;
  tools: RegisteredTool[];
  /**
   * The screens of your product the assistant should be able to ground on
   * (P-206). Registered in the same handshake as the tools, so code-first setup
   * stays one round trip — and a descriptor may reference a tool this very
   * manifest just created.
   */
  contexts?: AppContextDescriptor[];
  /**
   * Stable per-process id. Defaults to a random one, which is right for most
   * deployments; set it when you want a restart to reuse its row.
   */
  instanceId?: string;
  /** Milliseconds a handler may run before its AbortSignal fires. Default 55s. */
  handlerTimeoutMs?: number;
  /** How often to extend the lease while a handler runs. Default 20s. */
  heartbeatMs?: number;
  /** Called on transport errors. Defaults to console.error. */
  onError?: (err: unknown) => void;
  /** Injectable fetch (tests, non-global-fetch runtimes). */
  fetch?: typeof fetch;
}

/** A running worker. */
export interface Worker {
  /**
   * Stop claiming and wait for in-flight handlers to finish. Call this from
   * SIGTERM: a handler killed mid-write is exactly the case Pradra refuses to
   * retry, so letting it finish is what keeps the work from being lost.
   */
  stop(): Promise<void>;
  /** Resolves when the loop has exited. */
  readonly done: Promise<void>;
  /** Resolves once the first registration handshake has completed. */
  readonly ready: Promise<RegisterResult>;
  readonly instanceId: string;
}

const DEFAULT_HANDLER_TIMEOUT_MS = 55_000;
const DEFAULT_HEARTBEAT_MS = 20_000;
const MAX_BACKOFF_MS = 30_000;

function randomId(): string {
  return Math.random().toString(36).slice(2, 10);
}

/**
 * The pid when there is one. Read defensively so the SDK stays usable on
 * runtimes without a Node `process` (Deno, Bun, edge workers) without dragging
 * in @types/node.
 */
function processId(): string | number {
  const p = (globalThis as { process?: { pid?: number } }).process;
  return p?.pid ?? randomId();
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/**
 * Start a worker. Returns immediately; the loop runs in the background.
 *
 * Registration is retried rather than thrown, because a worker that starts
 * while the platform is briefly unreachable should join when it recovers — but
 * a REFUSED manifest (a fence violation, 4xx) is fatal: that is a bug in the
 * deploy, and silently retrying it would hide it.
 */
export function runWorker(opts: WorkerOptions): Worker {
  const instanceId = opts.instanceId ?? `${randomId()}-${processId()}`;
  const handlerTimeoutMs = opts.handlerTimeoutMs ?? DEFAULT_HANDLER_TIMEOUT_MS;
  const heartbeatMs = opts.heartbeatMs ?? DEFAULT_HEARTBEAT_MS;
  const onError =
    opts.onError ?? ((err: unknown) => console.error("[pradra worker]", err));

  const http = new HttpClient({
    baseUrl: opts.baseUrl,
    token: opts.apiKey,
    fetch: opts.fetch,
  });

  const byName = new Map<string, RegisteredTool>();
  for (const t of opts.tools) {
    if (byName.has(t.name)) {
      throw new Error(`duplicate tool name "${t.name}" in this worker`);
    }
    byName.set(t.name, t);
  }

  const base = `/organizations/${encodeURIComponent(opts.orgId)}`;
  const poolPath = `${base}/tool-worker-pools/${encodeURIComponent(opts.pool)}`;

  let stopping = false;
  const inFlight = new Set<Promise<void>>();
  let resolveReady!: (r: RegisterResult) => void;
  let rejectReady!: (e: unknown) => void;
  const ready = new Promise<RegisterResult>((res, rej) => {
    resolveReady = res;
    rejectReady = rej;
  });

  async function register(): Promise<RegisterResult> {
    const env = await http.request<{ data: RegisterResult }>(
      "POST",
      `${poolPath}/register`,
      {
        instance_id: instanceId,
        sdk_version: VERSION,
        tools: opts.tools.map(toManifestEntry),
        ...(opts.contexts?.length
          ? { contexts: opts.contexts.map(toContextBody) }
          : {}),
      },
    );
    return env.data;
  }

  async function claim(): Promise<ClaimedJob | null> {
    const env = await http.request<{ data: ClaimedJob } | null>(
      "POST",
      `${poolPath}/claim`,
      { instance_id: instanceId },
    );
    // 204 (empty queue) decodes to null — poll again.
    return env?.data ?? null;
  }

  async function report(
    jobId: string,
    output: unknown,
    error: string,
  ): Promise<void> {
    await http.request("POST", `${base}/tool-jobs/${jobId}/result`, {
      instance_id: instanceId,
      output: error ? undefined : normalizeOutput(output),
      error,
    });
  }

  /**
   * Run one handler, keeping its lease alive, and report whatever comes back.
   * A thrown handler is reported as an error string, not swallowed and not
   * allowed to kill the worker: on the platform side it becomes an observation
   * the agent can react to.
   */
  async function execute(job: ClaimedJob): Promise<void> {
    const t = byName.get(job.tool);
    if (!t) {
      // The registry and this process disagree — report rather than hang. This
      // happens for a moment during a rolling deploy.
      await report(job.job_id, null, `tool "${job.tool}" is not served by this worker`);
      return;
    }

    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), handlerTimeoutMs);
    const beat = setInterval(() => {
      http
        .request("POST", `${base}/tool-jobs/${job.job_id}/heartbeat`, {
          instance_id: instanceId,
        })
        .catch(onError);
    }, heartbeatMs);

    const ctx: ToolContext = {
      jobId: job.job_id,
      runId: job.run_id,
      attempt: job.attempt,
      principal: job.principal ?? {},
      signal: controller.signal,
    };

    try {
      const out = await t.handler(job.args, ctx as ToolContext<never>);
      await report(job.job_id, out, "");
    } catch (err) {
      // Only the message crosses the wire. A stack trace can carry file paths
      // and internals, and it is of no use to the model — it stays in YOUR logs.
      onError(err);
      await report(job.job_id, null, errorMessage(err));
    } finally {
      clearTimeout(timeout);
      clearInterval(beat);
    }
  }

  async function loop(): Promise<void> {
    let backoff = 500;

    // Registration first: a refused manifest must stop the process, not become
    // a worker that looks healthy and fails every call.
    for (;;) {
      try {
        const res = await register();
        resolveReady(res);
        backoff = 500;
        break;
      } catch (err) {
        if (isClientError(err)) {
          rejectReady(err);
          onError(err);
          return;
        }
        if (stopping) {
          rejectReady(err);
          return;
        }
        onError(err);
        await sleep(backoff);
        backoff = Math.min(backoff * 2, MAX_BACKOFF_MS);
      }
    }

    while (!stopping) {
      try {
        const job = await claim();
        backoff = 500;
        if (!job) continue; // long-poll elapsed with an empty queue
        const p = execute(job).finally(() => inFlight.delete(p));
        inFlight.add(p);
      } catch (err) {
        if (stopping) break;
        onError(err);
        await sleep(backoff);
        backoff = Math.min(backoff * 2, MAX_BACKOFF_MS);
      }
    }

    // Drain: finish what we already claimed. Abandoning a claimed write job
    // would leave it to the lease reaper, which deliberately will NOT retry it.
    await Promise.allSettled([...inFlight]);
  }

  const done = loop().catch((err) => {
    onError(err);
  });

  return {
    instanceId,
    ready,
    done,
    async stop() {
      stopping = true;
      await done;
    },
  };
}

const VERSION = "0.1.0";

function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message || err.name;
  return String(err);
}

/** A 4xx is a bug in the declaration; retrying it would only hide it. */
function isClientError(err: unknown): boolean {
  const status = (err as ApiError | undefined)?.status;
  return typeof status === "number" && status >= 400 && status < 500;
}

/**
 * The platform stores a tool result as a JSON object. A handler that returns a
 * scalar or an array is wrapped rather than rejected — returning `rows` from a
 * list query is natural, and failing the call over it would be pedantic.
 */
function normalizeOutput(out: unknown): Record<string, unknown> {
  if (out === null || out === undefined) return {};
  if (Array.isArray(out)) return { items: out };
  if (typeof out === "object") return out as Record<string, unknown>;
  return { value: out };
}

/** Project a descriptor into its wire shape. */
function toContextBody(d: AppContextDescriptor): Record<string, unknown> {
  return {
    context_type: d.contextType,
    scope: d.scope,
    pinned_tools: d.pinnedTools ?? [],
    prefetch_tool: d.prefetch?.tool ?? "",
    prefetch_args: d.prefetch?.args ?? {},
    digest_fields: (d.prefetch?.digest ?? []).map((f) => ({
      path: f.path,
      label: f.label ?? "",
    })),
    digest_max_chars: d.prefetch?.maxChars ?? 0,
  };
}
