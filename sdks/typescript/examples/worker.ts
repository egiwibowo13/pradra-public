/**
 * A complete Pradra worker: two tools wrapping "your" business services,
 * connected to the platform by one outbound call.
 *
 * Run:
 *   PRADRA_URL=http://localhost:8080 \
 *   PRADRA_API_KEY=aif_… \
 *   PRADRA_ORG_ID=… \
 *   node --experimental-strip-types examples/worker.ts
 *
 * The pool must exist first:
 *   POST /api/v1/organizations/{org}/tool-worker-pools  {"name":"ecommerce-prod"}
 */
import { runWorker, tool } from "../src/index.ts";

// Stand-ins for the services you already have.
const orderService = {
  async findOne(orderId: number, tenantId: string) {
    return { order_id: orderId, tenant: tenantId, status: "in_transit", eta: "2026-08-02" };
  },
};
const refundService = {
  async issue(args: { order_id: number; amount: number }, idempotencyKey: string) {
    return { refund_id: `rf_${idempotencyKey.slice(0, 8)}`, ...args };
  },
};

/** The identity YOUR server attaches to a run. */
interface Principal {
  tenant_id: string;
  user_id?: string;
}

const getOrderStatus = tool<{ order_id: "integer" }, Principal>({
  name: "get_order_status",
  description: "Status and ETA of one order. Returns order_id, status, eta.",
  sideEffect: "read_only",
  input: { order_id: "integer" },
  handler: async ({ order_id }, ctx) =>
    // ALWAYS scope with ctx.principal. The order_id came from the model, which
    // does not know which of your customers is asking — so it is not a tenant
    // boundary, and a guessed id would otherwise reach your database.
    orderService.findOne(order_id, ctx.principal.tenant_id),
});

const issueRefund = tool<{ order_id: "integer"; amount: "number" }, Principal>({
  name: "issue_refund",
  description: "Refund an order. Requires human approval before it runs.",
  // Pradra parks this for approval every time, and re-checks the APPROVER's
  // permission from scratch — no approval code in this file.
  sideEffect: "consequential",
  permission: "manage:refund",
  input: { order_id: "integer", amount: "number" },
  handler: async (args, ctx) =>
    // ctx.jobId is stable per attempt; use it to make your write idempotent.
    refundService.issue(args, ctx.jobId),
});

const worker = runWorker({
  baseUrl: process.env.PRADRA_URL ?? "http://localhost:8080",
  apiKey: process.env.PRADRA_API_KEY ?? "",
  orgId: process.env.PRADRA_ORG_ID ?? "",
  pool: "ecommerce-prod",
  tools: [getOrderStatus, issueRefund],
});

worker.ready.then(
  (r) => console.log("worker registered:", r.registry),
  (err) => {
    // A refused manifest is a deploy bug (e.g. you tried to weaken a
    // side-effect class), not a transient error — fail loudly.
    console.error("registration refused:", err);
    process.exit(1);
  },
);

// Finish in-flight handlers before exiting. A write abandoned mid-flight is the
// one case Pradra will not retry for you.
process.on("SIGTERM", () => void worker.stop());
process.on("SIGINT", () => void worker.stop());
