/**
 * Tool definitions — the developer-facing surface of P-201.
 *
 * A tool is a plain function wrapping a service you already have. What makes it
 * a Pradra tool is the declaration around it: a typed argument contract and a
 * side-effect class. Both are enforced on the platform side before your handler
 * is ever called.
 */

import {
  type FieldMap,
  type InferArgs,
  type InputContract,
  type OutputContract,
  toInputContract,
  toOutputContract,
} from "./contract.ts";

/**
 * How much control a call demands. This is the single most important field on
 * a tool, and it is a DECLARATION — Pradra cannot infer whether your function
 * writes.
 *
 * - `read_only`         runs freely inside the loop; may be retried.
 * - `reversible_write`  runs only if the agent capability opted in; never retried.
 * - `consequential`     ALWAYS parks for human approval; never retried.
 *
 * Once declared, it cannot be weakened by a later deploy: the platform refuses
 * a manifest that lowers it (409). Getting it wrong the first time is possible;
 * quietly removing the gate afterwards is not.
 */
export type SideEffect = "read_only" | "reversible_write" | "consequential";

/**
 * What a handler is told about the call it is serving.
 *
 * `principal` is the important one. It is YOUR end-user identity, passed by
 * YOUR server when it started the run — never by the model, which does not know
 * and must not know which of your customers is asking. Scope your queries with
 * it. Arguments came from the model and are not a tenant boundary.
 */
export interface ToolContext<TPrincipal = Record<string, unknown>> {
  /**
   * Stable id of this attempt's job. Use it as an idempotency key for your own
   * writes — Pradra guarantees it never blindly re-sends a write tool, but it
   * cannot make code it does not own exactly-once.
   */
  jobId: string;
  /** The agent run this call belongs to, when it came from one. */
  runId?: string;
  /** 1 on the first attempt. Only read-only tools are ever retried. */
  attempt: number;
  /** The caller-supplied end-user identity. Scope with this, always. */
  principal: TPrincipal;
  /** Aborted when the lease is about to lapse or the worker is shutting down. */
  signal: AbortSignal;
}

/**
 * How a tool advertises itself to the platform's deterministic tool selector
 * (P-206).
 *
 * At a handful of tools this is unnecessary. Past roughly a dozen it stops
 * being optional: every granted tool's manifest is tokens in EVERY turn of the
 * loop, and a long catalogue makes the model's choice worse, not better. So the
 * platform offers the model a budgeted subset, chosen from this metadata.
 *
 * Routing decides what is OFFERED, never what may run — so unlike `sideEffect`
 * and `permission`, changing it in a later deploy is not fenced.
 */
export interface ToolRouting {
  /** Words that should surface this tool ("refund", "invoice"). */
  keywords?: string[];
  /**
   * Regular expressions for shapes a keyword cannot express — an order-number
   * format, an SKU. Validated when the manifest is registered, so a bad one
   * fails your deploy rather than a user's question.
   */
  patterns?: string[];
  /** Breaks ties between equal scores. Higher wins. */
  priority?: number;
  /**
   * Offer this tool when NOTHING scores. Give at least one tool this, or a
   * vague opening message reaches the model with an empty catalogue and it can
   * only guess.
   */
  fallback?: boolean;
}

/** A tool as declared by the developer. */
export interface ToolDefinition<
  M extends FieldMap = FieldMap,
  TPrincipal = Record<string, unknown>,
> {
  name: string;
  description?: string;
  sideEffect: SideEffect;
  /** Optional `action:resource` RBAC permission. Never droppable once declared. */
  permission?: string;
  /** Relative cost drawn down against the run's tool budget. */
  costWeight?: number;
  /** Selection metadata for the platform's tool budget (P-206). */
  routing?: ToolRouting;
  input?: M | InputContract;
  output?: FieldMap | OutputContract;
  handler: (
    args: InferArgs<M>,
    ctx: ToolContext<TPrincipal>,
  ) => Promise<unknown> | unknown;
}

/** The internal, erased form the worker runtime carries. */
export interface RegisteredTool {
  name: string;
  description: string;
  sideEffect: SideEffect;
  permission: string;
  costWeight: number;
  routing: ToolRouting;
  inputSchema: InputContract;
  outputSchema: OutputContract;
  handler: (
    args: Record<string, unknown>,
    ctx: ToolContext<never>,
  ) => Promise<unknown> | unknown;
}

const NAME_RE = /^[a-z][a-z0-9_]{0,127}$/;

/**
 * Declare a tool.
 *
 * ```ts
 * export const getOrderStatus = tool({
 *   name: "get_order_status",
 *   description: "Status and ETA of one order.",
 *   sideEffect: "read_only",
 *   input: { order_id: "integer" },
 *   handler: async ({ order_id }, ctx) =>
 *     orderService.findOne(order_id, ctx.principal.tenant_id),
 * });
 * ```
 *
 * Everything is validated here, at module load — a bad declaration fails when
 * you start the process, not on the first call in production.
 */
export function tool<M extends FieldMap, TPrincipal = Record<string, unknown>>(
  def: ToolDefinition<M, TPrincipal>,
): RegisteredTool {
  const name = def.name?.trim();
  if (!name || !NAME_RE.test(name)) {
    throw new Error(
      `tool name "${def.name}" must be snake_case, start with a letter, and be at most 128 characters`,
    );
  }
  if (
    def.sideEffect !== "read_only" &&
    def.sideEffect !== "reversible_write" &&
    def.sideEffect !== "consequential"
  ) {
    throw new Error(
      `tool "${name}": sideEffect must be read_only, reversible_write, or consequential`,
    );
  }
  if (def.permission && def.permission.split(":").length !== 2) {
    throw new Error(
      `tool "${name}": permission must be "action:resource", got "${def.permission}"`,
    );
  }
  if (typeof def.handler !== "function") {
    throw new Error(`tool "${name}": handler must be a function`);
  }
  for (const p of def.routing?.patterns ?? []) {
    try {
      new RegExp(p, "i");
    } catch (err) {
      // Fail at module load, like every other declaration error here: a bad
      // pattern discovered at request time is a routing miss nobody can see.
      throw new Error(`tool "${name}": routing pattern ${p} is not a valid regular expression: ${String(err)}`);
    }
  }

  return {
    name,
    description: def.description ?? "",
    sideEffect: def.sideEffect,
    permission: def.permission ?? "",
    costWeight: def.costWeight ?? 1,
    routing: def.routing ?? {},
    inputSchema: toInputContract(def.input, `tool "${name}".input`),
    outputSchema: toOutputContract(def.output, `tool "${name}".output`),
    handler: def.handler as RegisteredTool["handler"],
  };
}

/** The manifest entry sent to the platform on connect. */
export interface ManifestEntry {
  name: string;
  description: string;
  input_schema: InputContract;
  output_schema: OutputContract;
  side_effect_class: SideEffect;
  cost_weight: number;
  permission: string;
  routing?: {
    keywords?: string[];
    patterns?: string[];
    priority?: number;
    fallback?: boolean;
  };
}

/** Project a registered tool into its wire manifest entry. */
export function toManifestEntry(t: RegisteredTool): ManifestEntry {
  return {
    name: t.name,
    description: t.description,
    input_schema: t.inputSchema,
    output_schema: t.outputSchema,
    side_effect_class: t.sideEffect,
    cost_weight: t.costWeight,
    permission: t.permission,
    // Omitted entirely when empty, so a tool that declares no routing produces
    // the byte-identical manifest entry it did before P-206 — the platform
    // compares manifests to decide whether anything changed, and an empty
    // object would make every worker restart look like an edit.
    ...(hasRouting(t.routing) ? { routing: t.routing } : {}),
  };
}

function hasRouting(r: ToolRouting): boolean {
  return Boolean(
    r.keywords?.length || r.patterns?.length || r.priority || r.fallback,
  );
}

/**
 * A tool backed by a trained ML capability rather than your code.
 *
 * This is the piece a general-purpose agent SDK cannot offer: the agent calls a
 * model that went through training, evaluation and the P-051 acceptance gate,
 * through the SAME contract-validated prediction path the public endpoint uses
 * — in the same loop, trace and budget as your own tools.
 *
 * It is a REGISTRY entry, not a worker tool: no handler runs in your process,
 * so it is created through the console/API rather than a worker manifest. This
 * helper builds the request body for you.
 */
export interface MlToolSpec {
  name: string;
  description?: string;
  /** UUID of the capability to predict. */
  capabilityId: string;
  input?: FieldMap | InputContract;
  output?: FieldMap | OutputContract;
  costWeight?: number;
}

/** The `agent_tools` create body for an ML-backed tool. */
export interface MlToolBody {
  name: string;
  description: string;
  input_schema: InputContract;
  output_schema: OutputContract;
  side_effect_class: "read_only";
  cost_weight: number;
  backing: "native";
  backing_ref: { kind: "predict"; capability_id: string };
}

/** Build the registry body for an ML-backed tool. */
export function mlTool(spec: MlToolSpec): MlToolBody {
  const name = spec.name?.trim();
  if (!name || !NAME_RE.test(name)) {
    throw new Error(`mlTool name "${spec.name}" must be snake_case`);
  }
  if (!spec.capabilityId) {
    throw new Error(`mlTool "${name}": capabilityId is required`);
  }
  return {
    name,
    description: spec.description ?? "",
    input_schema: toInputContract(spec.input, `mlTool "${name}".input`),
    output_schema: toOutputContract(spec.output, `mlTool "${name}".output`),
    // Scoring a model changes nothing in the world; the write path is a
    // deployment concern, not a prediction one.
    side_effect_class: "read_only",
    cost_weight: spec.costWeight ?? 1,
    backing: "native",
    backing_ref: { kind: "predict", capability_id: spec.capabilityId },
  };
}
