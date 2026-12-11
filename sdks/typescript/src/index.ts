/**
 * Official TypeScript SDK for Pradra Studio (aiforge).
 *
 * Two halves, and the split is the whole design:
 *
 * 1. **What your product CALLS** — `Pradra`: predictions, agent runs, model
 *    adapters, knowledge sources.
 * 2. **What your product SERVES** — `tool()` + `runWorker()`: your own business
 *    code, executed in your own process, reached by an OUTBOUND connection so
 *    nothing has to be publicly reachable.
 *
 * ```ts
 * import { Pradra, tool, runWorker } from "@pradra/sdk";
 *
 * const getOrderStatus = tool({
 *   name: "get_order_status",
 *   sideEffect: "read_only",
 *   input: { order_id: "integer" },
 *   handler: ({ order_id }, ctx) =>
 *     orderService.findOne(order_id, ctx.principal.tenant_id),
 * });
 *
 * runWorker({ baseUrl, apiKey, orgId, pool: "ecommerce-prod", tools: [getOrderStatus] });
 *
 * const pradra = new Pradra({ baseUrl, apiKey, orgId });
 * const run = await pradra.agents.run(capabilityId, {
 *   goal: { objective: "Where is order 12345?" },
 *   principal: { tenant_id: "store-a" },   // from YOUR session, never the model
 * });
 * ```
 *
 * ## The one rule
 *
 * **Scope every handler with `ctx.principal`, never with the model's arguments
 * alone.** One agent capability serves all of your customers; Pradra does not
 * know your customers exist and cannot stop a guessed id from reaching your
 * database. `principal` comes from your server, is never shown to the model,
 * and is the only sound tenant boundary you have.
 */

export {
  ApiError,
  type ApiErrorBody,
  API_PREFIX,
  HttpClient,
  SDK_VERSION,
} from "./http.ts";

export {
  type AgentRun,
  type AgentRunStatus,
  type AgentStep,
  Client,
  type ClientOptions,
  type CreateSessionOptions,
  type KnowledgeFile,
  type KnowledgeSearchHit,
  type KnowledgeSearchOptions,
  type KnowledgeSearchResult,
  type KnowledgeSourceInput,
  type ModelAdapterInput,
  Pradra,
  type PredictResult,
  type RunAgentOptions,
  type Session,
  type SessionMessage,
  type SessionStatus,
  type SessionTurn,
  type TokenPair,
  type User,
} from "./client.ts";

export {
  ContractError,
  type ContractField,
  type FieldMap,
  type FieldSpec,
  type FieldType,
  type InferArgs,
  type InputContract,
  type OutputContract,
  toInputContract,
  toOutputContract,
} from "./contract.ts";

export {
  type ManifestEntry,
  type MlToolBody,
  type MlToolSpec,
  mlTool,
  type RegisteredTool,
  type SideEffect,
  tool,
  type ToolRouting,
  type ToolContext,
  type ToolDefinition,
  toManifestEntry,
} from "./tool.ts";

export {
  type AppContextDescriptor,
  type RegisterResult,
  runWorker,
  type Worker,
  type WorkerOptions,
} from "./worker.ts";

export {
  ATTEMPT_HEADER,
  CALL_ID_HEADER,
  createToolHandler,
  createWebhookHandler,
  DEFAULT_TOLERANCE_SECONDS,
  type ExpressLikeApp,
  mountTools,
  type MountToolsOptions,
  SIGNATURE_HEADER,
  SIGNATURE_VERSION,
  signPayload,
  TIMESTAMP_HEADER,
  TOOL_HEADER,
  verifySignature,
  type WebhookCall,
  type WebhookResult,
} from "./webhook.ts";

export {
  type ApprovalRequiredEvent,
  type DeltaEvent,
  type DoneEvent,
  type ErrorEvent,
  parseSSE,
  type StateEvent,
  type StreamEvent,
  type StreamPhase,
  type ToolCallEvent,
  type ToolResultEvent,
  type UnknownEvent,
} from "./stream.ts";
