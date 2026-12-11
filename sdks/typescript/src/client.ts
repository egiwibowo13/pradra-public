/**
 * The Pradra client — everything a product calls, as opposed to everything it
 * serves (that is `runWorker`).
 */

import { HttpClient, type HttpOptions } from "./http.ts";
import { openStream, type StreamEvent } from "./stream.ts";
import type { MlToolBody } from "./tool.ts";

export interface User {
  id: string;
  email: string;
  [key: string]: unknown;
}

export interface TokenPair {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
  user: User;
}

export interface PredictResult {
  capability_id: string;
  outputs: Record<string, unknown>;
  usage?: { input_tokens?: number; output_tokens?: number };
  cost_usd?: number;
}

export type AgentRunStatus =
  | "queued"
  | "running"
  | "awaiting_approval"
  | "succeeded"
  | "failed"
  | "expired"
  | "cancelled";

export interface AgentStep {
  id: string;
  kind: string;
  tool_name?: string;
  status?: string;
  [key: string]: unknown;
}

export interface AgentRun {
  id: string;
  capability_id: string;
  status: AgentRunStatus;
  goal: Record<string, unknown>;
  result?: Record<string, unknown>;
  principal?: Record<string, unknown>;
  turns: number;
  cost_usd: number;
  error?: string;
  steps?: AgentStep[];
  [key: string]: unknown;
}

export interface RunAgentOptions {
  goal: Record<string, unknown>;
  /**
   * YOUR end-user identity (P-200 D6) — pass what your own session says, e.g.
   * `{ tenant_id, user_id }`. Pradra forwards it to every tool call as
   * `ctx.principal` and never shows it to the model, so it is the only sound
   * thing to scope customer data with. Max 2048 bytes encoded.
   *
   * Omit it when `sessionId` is set: the session's principal is stamped once
   * and inherited, and passing one here is refused rather than merged.
   */
  principal?: Record<string, unknown>;
  /**
   * Read this goal in the context of an existing conversation (P-204). The run
   * inherits the session's principal. The per-run trace is unaffected — a
   * session holds many runs.
   */
  sessionId?: string;
}

export type SessionStatus = "active" | "archived";

export interface Session {
  id: string;
  capability_id: string;
  org_id: string;
  workspace_id: string;
  external_ref?: string;
  principal?: Record<string, unknown>;
  title: string;
  context_summary?: string;
  status: SessionStatus;
  message_count: number;
  last_message_at?: string;
  [key: string]: unknown;
}

export interface SessionMessage {
  id: string;
  session_id: string;
  seq: number;
  role: "user" | "assistant" | "system";
  content: string;
  /**
   * Truncated tool output this turn saw, kept so follow-up questions about
   * already-retrieved data can be answered. Absent once it ages out of the
   * digest retention window.
   */
  tool_digest?: Record<string, unknown>;
  input_tokens?: number;
  output_tokens?: number;
  cost_usd?: number;
  run_id?: string;
  created_at: string;
  [key: string]: unknown;
}

export interface CreateSessionOptions {
  capabilityId: string;
  /**
   * YOUR own end-user's identifier. Your shoppers are not Pradra users and must
   * not become them — pass your id here so each of your customers gets their own
   * conversation instead of all of them sharing one.
   */
  externalRef?: string;
  title?: string;
  /**
   * The D6 principal, stamped ONCE here. It cannot be changed afterwards: if it
   * could, one request mid-conversation could re-point the agent — and every
   * tool handler it calls — at another customer's data.
   */
  principal?: Record<string, unknown>;
}

export interface SessionTurn {
  session_id: string;
  outputs?: Record<string, unknown>;
  /** `succeeded` for a generative answer; `accepted` when an agent run started. */
  status: "succeeded" | "accepted";
}

export interface ModelAdapterInput {
  name: string;
  description?: string;
  /** e.g. "anthropic" | "openai" | "selfhosted". */
  provider: string;
  /** The EXACT model identifier. Pinning it is what anchors lineage. */
  modelIdentifier: string;
  apiKey?: string;
  /** Reference a central secret-store entry instead of passing a raw key. */
  secretId?: string;
  baseUrl?: string;
  inputCostPerMillion?: number;
  outputCostPerMillion?: number;
}

export interface KnowledgeSourceInput {
  workspaceId: string;
  name: string;
  description?: string;
  /** The embedding adapter's id — query vectors must come from the same model. */
  adapterId: string;
  embeddingModel?: string;
  chunkSize?: number;
  chunkOverlap?: number;
  piiScanEnabled?: boolean;
}

/** A file to ingest: bytes plus the name the format is decided from. */
export interface KnowledgeFile {
  filename: string;
  content: Uint8Array | ArrayBuffer | Blob;
  /** Optional; the server sniffs the bytes regardless. */
  contentType?: string;
}

export interface KnowledgeSearchOptions {
  sourceVersion?: number;
  /**
   * `comprehensive` widens the neighbour window — use it when the question
   * asks for a whole procedure rather than a single fact.
   */
  mode?: "normal" | "comprehensive";
  topK?: number;
  minScore?: number;
  hybrid?: boolean;
  contextWindow?: number;
}

export interface KnowledgeSearchHit {
  chunk_id: string;
  source_id: string;
  source_version: number;
  ordinal: number;
  /** 1-based. Absent when the document has no pages — never 0. */
  page?: number;
  /** Ready-made `[Title - Page N]` prefix. */
  citation: string;
  url?: string;
  score: number;
  match: "vector" | "lexical" | "neighbour";
  content: string;
}

export interface KnowledgeSearchResult {
  hits: KnowledgeSearchHit[];
  title: string;
  sourceVersion: number;
  /**
   * Passages dropped because they read as instructions aimed at the model.
   * Surfaced so your UI can say "some content was withheld" rather than let a
   * gap look like the document being silent on the question.
   */
  withheldForInjection: number;
}

export interface ClientOptions extends Omit<HttpOptions, "token"> {
  /**
   * A JWT access token or a long-lived API token (`aif_<8hex>.<32hex>`) — both
   * go in the same `Authorization: Bearer` header.
   */
  token?: string;
  /** Alias for `token`, matching the worker's option name. */
  apiKey?: string;
  /** Default organization for org-scoped calls (adapters, pools, secrets). */
  orgId?: string;
}

/**
 * Client for a single Pradra host.
 *
 * ```ts
 * const pradra = new Pradra({ baseUrl, apiKey, orgId });
 * const run = await pradra.agents.run(capabilityId, {
 *   goal: { objective: "Where is order 12345?" },
 *   principal: { tenant_id: "store-a" },
 * });
 * ```
 */
export class Pradra {
  private readonly http: HttpClient;
  private readonly defaultOrgId?: string;

  constructor(opts: ClientOptions) {
    this.http = new HttpClient({
      baseUrl: opts.baseUrl,
      token: opts.token ?? opts.apiKey,
      fetch: opts.fetch,
    });
    this.defaultOrgId = opts.orgId;
  }

  /** The bearer token in use; set by `login()`. */
  get token(): string | undefined {
    return this.http.token;
  }

  // ── auth ───────────────────────────────────────────────────────────────────

  /** Exchange credentials for a token pair and store the access token. */
  async login(email: string, password: string): Promise<TokenPair> {
    const pair = await this.http.request<TokenPair>("POST", "/auth/login", {
      email,
      password,
    });
    this.http.token = pair.access_token;
    return pair;
  }

  /** Rotate a refresh token; stores and returns the new access token. */
  async refresh(refreshToken: string): Promise<TokenPair> {
    const pair = await this.http.request<TokenPair>("POST", "/auth/refresh", {
      refresh_token: refreshToken,
    });
    this.http.token = pair.access_token;
    return pair;
  }

  // ── prediction ─────────────────────────────────────────────────────────────

  /**
   * Run a real-time prediction. Works identically for a classic ML capability
   * and a generative one — a REST consumer cannot tell them apart (P-141).
   */
  async predict(
    capability: string,
    inputs: Record<string, unknown>,
    opts: { sessionId?: string } = {},
  ): Promise<PredictResult> {
    const env = await this.http.request<{ data: PredictResult }>(
      "POST",
      `/predict/${encodeURIComponent(capability)}`,
      // Without sessionId the body is exactly what it was before P-204, and the
      // call is stateless — same envelope, no history, no transcript.
      opts.sessionId ? { inputs, session_id: opts.sessionId } : { inputs },
    );
    return env.data;
  }

  /**
   * Run a generative prediction and receive it progressively (P-205).
   *
   * ```ts
   * for await (const ev of pradra.predictStream(capabilityId, { question })) {
   *   if (ev.type === "delta") process.stdout.write(ev.text);
   *   if (ev.type === "done") console.log("\ncost", ev.cost_usd);
   * }
   * ```
   *
   * Every gate the non-streaming call passes applies here too, in the same
   * order: an exhausted budget arrives as an `error` event with code
   * `RATE_LIMITED` and no text at all, and what the platform stores in the
   * transcript is exactly the deltas you received.
   *
   * `break` out of the loop to hang up — that cancels the request, and the
   * platform stops generating rather than billing for text nobody reads.
   * Classic ML and embedding capabilities are refused: neither has a partial
   * answer worth showing.
   */
  predictStream(
    capability: string,
    inputs: Record<string, unknown>,
    opts: { sessionId?: string; signal?: AbortSignal } = {},
  ): AsyncGenerator<StreamEvent> {
    return openStream(() =>
      this.http.raw(
        "POST",
        `/predict/${encodeURIComponent(capability)}/stream`,
        opts.sessionId ? { inputs, session_id: opts.sessionId } : { inputs },
        "text/event-stream",
        opts.signal,
      ),
    );
  }

  // ── agents ─────────────────────────────────────────────────────────────────

  readonly agents = {
    /**
     * Start an agent run. Returns as soon as the run is recorded (202) — poll
     * `get()` for the outcome, or check for `awaiting_approval`.
     */
    run: async (
      capabilityId: string,
      opts: RunAgentOptions,
    ): Promise<AgentRun> => {
      const env = await this.http.request<{ data: AgentRun }>(
        "POST",
        `/capabilities/${encodeURIComponent(capabilityId)}/agent-runs`,
        {
          goal: opts.goal,
          principal: opts.principal,
          session_id: opts.sessionId,
        },
      );
      return env.data;
    },

    /**
     * Start an agent run and watch it work (P-205).
     *
     * Events are progress, not the model's thinking: `state`, `tool_call`,
     * `tool_result`, then one `delta` with the finalized answer and `done`.
     * A run that needs a human emits `approval_required` and the stream ends —
     * approve the step id, then read the outcome with `get()`.
     *
     * Hanging up does NOT cancel the run: its trace and any side effect it
     * already caused stand. Collect the answer with `get(runId)`.
     */
    stream: (
      capabilityId: string,
      opts: RunAgentOptions & { signal?: AbortSignal },
    ): AsyncGenerator<StreamEvent> =>
      openStream(() =>
        this.http.raw(
          "POST",
          `/agents/${encodeURIComponent(capabilityId)}/runs/stream`,
          {
            goal: opts.goal,
            principal: opts.principal,
            session_id: opts.sessionId,
          },
          "text/event-stream",
          opts.signal,
        ),
      ),

    /** Read a run and its full trace. */
    get: async (runId: string): Promise<AgentRun> => {
      const env = await this.http.request<{ data: AgentRun }>(
        "GET",
        `/agent-runs/${encodeURIComponent(runId)}`,
      );
      return env.data;
    },

    /** List a capability's runs. */
    list: async (capabilityId: string): Promise<AgentRun[]> => {
      const env = await this.http.request<{ data: AgentRun[] }>(
        "GET",
        `/capabilities/${encodeURIComponent(capabilityId)}/agent-runs`,
      );
      return env.data ?? [];
    },

    /**
     * Approve a parked consequential tool call. The APPROVER's permission is
     * re-checked from scratch at this moment — approval is never trusted from
     * the time the call was parked.
     */
    approve: async (stepId: string): Promise<void> => {
      await this.http.request(
        "POST",
        `/agent-steps/${encodeURIComponent(stepId)}/approve`,
      );
    },

    /** Reject a parked call. The run continues; production is untouched. */
    reject: async (stepId: string, reason?: string): Promise<void> => {
      await this.http.request(
        "POST",
        `/agent-steps/${encodeURIComponent(stepId)}/reject`,
        reason ? { reason } : undefined,
      );
    },

    /** Poll a run until it stops changing. */
    wait: async (
      runId: string,
      opts: { timeoutMs?: number; intervalMs?: number } = {},
    ): Promise<AgentRun> => {
      const deadline = Date.now() + (opts.timeoutMs ?? 120_000);
      const interval = opts.intervalMs ?? 1_000;
      for (;;) {
        const run = await this.agents.get(runId);
        // awaiting_approval is terminal FOR THE CALLER: nothing else will
        // happen until a human decides, so spinning here would be a lie.
        if (
          run.status !== "queued" &&
          run.status !== "running"
        ) {
          return run;
        }
        if (Date.now() > deadline) return run;
        await new Promise((r) => setTimeout(r, interval));
      }
    },
  };

  // ── sessions (P-204) ───────────────────────────────────────────────────────

  /**
   * Conversations. Without a session, `predict` and `agents.run` are amnesiac —
   * each call stands alone — so a chat-shaped product needs one.
   *
   * ```ts
   * const chat = await pradra.sessions.create({
   *   capabilityId,
   *   externalRef: "shopper_991",              // YOUR user, not a Pradra user
   *   principal: { tenant_id: "store-a" },     // stamped once, immutable
   * });
   * await pradra.sessions.send(chat.id, { message: "Where is order 12345?" });
   * await pradra.sessions.send(chat.id, { message: "And the second one?" });
   * ```
   *
   * The second question resolves because the transcript is replayed, and because
   * each turn keeps a digest of what its tools returned — so a follow-up can ask
   * about data that never appeared in the prose answer.
   */
  readonly sessions = {
    /**
     * Open a conversation against one generative or agent capability.
     *
     * Give each of YOUR end users their own session (`externalRef`): sharing one
     * across customers leaks conversation between them. `principal` is stamped
     * here and can never be changed — that is what stops a live conversation
     * from being re-pointed at another customer's data halfway through.
     */
    create: async (opts: CreateSessionOptions): Promise<Session> => {
      const env = await this.http.request<{ data: Session }>(
        "POST",
        "/sessions",
        {
          capability_id: opts.capabilityId,
          external_ref: opts.externalRef,
          title: opts.title,
          principal: opts.principal,
        },
      );
      return env.data;
    },

    /**
     * Send one turn. A generative capability answers with its outputs; an agent
     * capability answers `{ status: "accepted" }` plus a `run_id` in `outputs` to
     * poll with `agents.wait()` — the same asynchrony `agents.run` has.
     */
    send: async (
      sessionId: string,
      inputs: Record<string, unknown>,
    ): Promise<SessionTurn> => {
      const env = await this.http.request<{ data: SessionTurn }>(
        "POST",
        `/sessions/${encodeURIComponent(sessionId)}/messages`,
        { inputs },
      );
      return env.data;
    },

    /** Read the transcript, in replay order. */
    messages: async (sessionId: string): Promise<SessionMessage[]> => {
      const env = await this.http.request<{ data: SessionMessage[] }>(
        "GET",
        `/sessions/${encodeURIComponent(sessionId)}/messages`,
      );
      return env.data ?? [];
    },

    get: async (sessionId: string): Promise<Session> => {
      const env = await this.http.request<{ data: Session }>(
        "GET",
        `/sessions/${encodeURIComponent(sessionId)}`,
      );
      return env.data;
    },

    /**
     * List conversations. Pass `externalRef` to get one of your end users' own
     * chat history.
     */
    list: async (opts: {
      capabilityId?: string;
      workspaceId?: string;
      externalRef?: string;
      status?: SessionStatus;
    }): Promise<Session[]> => {
      const q = new URLSearchParams();
      if (opts.capabilityId) q.set("capability_id", opts.capabilityId);
      if (opts.workspaceId) q.set("workspace_id", opts.workspaceId);
      if (opts.externalRef) q.set("external_ref", opts.externalRef);
      if (opts.status) q.set("status", opts.status);
      const env = await this.http.request<{ data: Session[] }>(
        "GET",
        `/sessions?${q.toString()}`,
      );
      return env.data ?? [];
    },

    /**
     * Rename or archive. Note there is no way to change `principal` — the API
     * refuses it rather than ignoring it, so a caller can never believe a
     * conversation was re-scoped when it was not.
     */
    update: async (
      sessionId: string,
      changes: { title?: string; status?: SessionStatus },
    ): Promise<Session> => {
      const env = await this.http.request<{ data: Session }>(
        "PATCH",
        `/sessions/${encodeURIComponent(sessionId)}`,
        changes,
      );
      return env.data;
    },

    /**
     * Delete a conversation. Any agent run it contained keeps its trace —
     * deleting a chat never deletes the record of what an agent actually did.
     */
    delete: async (sessionId: string): Promise<void> => {
      await this.http.request(
        "DELETE",
        `/sessions/${encodeURIComponent(sessionId)}`,
      );
    },
  };

  // ── model adapters (P-140) ─────────────────────────────────────────────────

  readonly modelAdapters = {
    /**
     * Register a provider/model and its API key. The key is sealed server-side
     * and is never returned by any endpoint, including this one.
     */
    create: async (
      input: ModelAdapterInput,
      orgId?: string,
    ): Promise<Record<string, unknown>> => {
      const env = await this.http.request<{ data: Record<string, unknown> }>(
        "POST",
        `/organizations/${this.org(orgId)}/model-adapters`,
        {
          name: input.name,
          description: input.description,
          provider: input.provider,
          model_identifier: input.modelIdentifier,
          config: {
            base_url: input.baseUrl,
            input_cost_per_million: input.inputCostPerMillion,
            output_cost_per_million: input.outputCostPerMillion,
          },
          secret: input.apiKey ? { api_key: input.apiKey } : undefined,
          secret_id: input.secretId,
        },
      );
      return env.data;
    },

    list: async (orgId?: string): Promise<Array<Record<string, unknown>>> => {
      const env = await this.http.request<{
        data: Array<Record<string, unknown>>;
      }>("GET", `/organizations/${this.org(orgId)}/model-adapters`);
      return env.data ?? [];
    },

    /**
     * Pin a capability version to an EXACT model identifier. Serving always
     * uses the pinned identifier, never the adapter's current one — that is
     * what makes a run provably served by the model that was evaluated.
     */
    pin: async (
      capabilityId: string,
      adapterId: string,
      orgId?: string,
    ): Promise<Record<string, unknown>> => {
      const env = await this.http.request<{ data: Record<string, unknown> }>(
        "PUT",
        `/organizations/${this.org(orgId)}/capabilities/${encodeURIComponent(capabilityId)}/model-pin`,
        { adapter_id: adapterId },
      );
      return env.data;
    },
  };

  // ── knowledge / RAG (P-143) ────────────────────────────────────────────────

  readonly knowledge = {
    create: async (
      input: KnowledgeSourceInput,
    ): Promise<Record<string, unknown>> => {
      const env = await this.http.request<{ data: Record<string, unknown> }>(
        "POST",
        "/knowledge-sources",
        {
          workspace_id: input.workspaceId,
          name: input.name,
          description: input.description,
          adapter_id: input.adapterId,
          embedding_model: input.embeddingModel,
          chunk_size: input.chunkSize,
          chunk_overlap: input.chunkOverlap,
          pii_scan_enabled: input.piiScanEnabled ?? true,
        },
      );
      return env.data;
    },

    /**
     * Create a source, or return the existing one with the same name in the
     * same workspace. Code-first setup runs on every deploy, so it has to be
     * idempotent — a second deploy must not leave two sources with one name and
     * no way to tell which one a capability is bound to.
     */
    upsert: async (
      input: KnowledgeSourceInput,
    ): Promise<Record<string, unknown>> => {
      const existing = await this.knowledge.list(input.workspaceId);
      const match = existing.find((s) => s["name"] === input.name);
      if (match) return match;
      return this.knowledge.create(input);
    },

    /**
     * Ingest into a source, as text or as a file. Returns 202 — extraction →
     * chunking → PII scan → embedding runs in the background; poll `get()`
     * until the status is terminal (`ready`, `flagged` or `failed`).
     *
     * A file's type is decided from its bytes and name, and an unsupported one
     * is refused immediately with a 422 rather than embedded as noise.
     * Supported: `.txt`, `.md`, `.csv`, `.pdf`.
     *
     * A scanned PDF (no text layer) comes back `flagged` with the reason in
     * `last_error` and NOTHING embedded — check the status, don't assume ready.
     */
    ingest: async (
      sourceId: string,
      content: string | KnowledgeFile,
    ): Promise<Record<string, unknown>> => {
      const path = `/knowledge-sources/${encodeURIComponent(sourceId)}/ingest`;
      if (typeof content === "string") {
        const env = await this.http.request<{ data: Record<string, unknown> }>(
          "POST",
          path,
          { content },
        );
        return env?.data ?? {};
      }
      const form = new FormData();
      const blob =
        content.content instanceof Blob
          ? content.content
          : new Blob([content.content as BlobPart], {
              type: content.contentType ?? "application/octet-stream",
            });
      form.append("file", blob, content.filename);
      const env = await this.http.request<{ data: Record<string, unknown> }>(
        "POST",
        path,
        form,
      );
      return env?.data ?? {};
    },

    /**
     * Search ONE source. The scope is the source you name — it is never widened
     * when nothing matches, because presenting another document as this one is
     * a failure you cannot see in the answer.
     */
    search: async (
      sourceId: string,
      query: string,
      opts: KnowledgeSearchOptions = {},
    ): Promise<KnowledgeSearchResult> => {
      const env = await this.http.request<{
        data: KnowledgeSearchHit[];
        meta: {
          title: string;
          source_version: number;
          withheld_for_injection: number;
        };
      }>("POST", `/knowledge-sources/${encodeURIComponent(sourceId)}/search`, {
        query,
        source_version: opts.sourceVersion,
        mode: opts.mode,
        top_k: opts.topK,
        min_score: opts.minScore,
        hybrid: opts.hybrid,
        context_window: opts.contextWindow,
      });
      return {
        hits: env.data ?? [],
        title: env.meta?.title ?? "",
        sourceVersion: env.meta?.source_version ?? 0,
        withheldForInjection: env.meta?.withheld_for_injection ?? 0,
      };
    },

    get: async (sourceId: string): Promise<Record<string, unknown>> => {
      const env = await this.http.request<{ data: Record<string, unknown> }>(
        "GET",
        `/knowledge-sources/${encodeURIComponent(sourceId)}`,
      );
      return env.data;
    },

    list: async (
      workspaceId: string,
    ): Promise<Array<Record<string, unknown>>> => {
      const env = await this.http.request<{
        data: Array<Record<string, unknown>>;
      }>("GET", `/knowledge-sources?workspace_id=${encodeURIComponent(workspaceId)}`);
      return env.data ?? [];
    },
  };

  // ── tool worker pools (P-201) ──────────────────────────────────────────────

  readonly pools = {
    create: async (
      name: string,
      description?: string,
      orgId?: string,
    ): Promise<Record<string, unknown>> => {
      const env = await this.http.request<{ data: Record<string, unknown> }>(
        "POST",
        `/organizations/${this.org(orgId)}/tool-worker-pools`,
        { name, description },
      );
      return env.data;
    },

    list: async (orgId?: string): Promise<Array<Record<string, unknown>>> => {
      const env = await this.http.request<{
        data: Array<Record<string, unknown>>;
      }>("GET", `/organizations/${this.org(orgId)}/tool-worker-pools`);
      return env.data ?? [];
    },
  };

  // ── tool registry (P-160) ──────────────────────────────────────────────────

  readonly tools = {
    /**
     * Register an ML-backed tool (see `mlTool`). Worker tools do NOT go through
     * here — they auto-register from the worker's manifest on connect.
     */
    createMl: async (
      body: MlToolBody,
      orgId?: string,
    ): Promise<Record<string, unknown>> => {
      const env = await this.http.request<{ data: Record<string, unknown> }>(
        "POST",
        `/organizations/${this.org(orgId)}/agent-tools`,
        body,
      );
      return env.data;
    },

    /**
     * Grant a tool to an agent capability. This is deliberately a separate,
     * human-authored step: a worker connecting can publish a tool DEFINITION
     * but can never widen what a running agent may call (P-200 D2).
     */
    grant: async (capabilityId: string, toolId: string): Promise<void> => {
      await this.http.request(
        "POST",
        `/capabilities/${encodeURIComponent(capabilityId)}/agent-tools/${encodeURIComponent(toolId)}`,
      );
    },
  };

  private org(orgId?: string): string {
    const id = orgId ?? this.defaultOrgId;
    if (!id) {
      throw new Error(
        "orgId is required — pass it to this call or set it on the client",
      );
    }
    return encodeURIComponent(id);
  }
}

/** @deprecated Renamed to `Pradra`. Kept so P-087 code keeps compiling. */
export const Client = Pradra;
