/**
 * Driving an agent from your product's server.
 *
 * Shows the two things that make this different from calling an LLM directly:
 * the `principal` you attach (so tool handlers can scope per customer), and the
 * `awaiting_approval` outcome you get for free on consequential tools.
 *
 * Run:
 *   PRADRA_URL=… PRADRA_API_KEY=… PRADRA_ORG_ID=… PRADRA_CAPABILITY_ID=… \
 *   node --experimental-strip-types examples/agent.ts
 */
import { Pradra } from "../src/index.ts";

const pradra = new Pradra({
  baseUrl: process.env.PRADRA_URL ?? "http://localhost:8080",
  apiKey: process.env.PRADRA_API_KEY ?? "",
  orgId: process.env.PRADRA_ORG_ID ?? "",
});

const capabilityId = process.env.PRADRA_CAPABILITY_ID ?? "";

// The principal comes from YOUR session — whoever is logged into your product.
// Never from user text, and never from the model.
const principal = { tenant_id: "store-a", user_id: "u_991" };

const started = await pradra.agents.run(capabilityId, {
  goal: { objective: "Order 12345 is late — what happened and can we refund it?" },
  principal,
});
console.log("run", started.id, started.status);

const run = await pradra.agents.wait(started.id, { timeoutMs: 120_000 });

switch (run.status) {
  case "succeeded":
    console.log("answer:", run.result);
    break;

  case "awaiting_approval": {
    // A consequential tool was proposed. Nothing has executed; the trace shows
    // exactly what is being asked for, and approving re-checks the approver's
    // permission from scratch.
    const parked = run.steps?.find((s) => s.status === "awaiting_approval");
    console.log("needs approval for:", parked?.tool_name, parked);
    // await pradra.agents.approve(parked!.id);
    break;
  }

  default:
    console.error(`run ${run.status}:`, run.error);
}

console.log(`turns=${run.turns} cost_usd=${run.cost_usd}`);
