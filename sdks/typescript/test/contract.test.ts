/**
 * Contract layer: the field map is both the wire contract and the source of
 * handler types, so a mistake here shows up as a runtime rejection on the
 * platform. These tests pin the mapping and the fail-early behaviour.
 */
import assert from "node:assert/strict";
import { test } from "node:test";

import {
  ContractError,
  toInputContract,
  toOutputContract,
} from "../src/contract.ts";
import { mlTool, tool, toManifestEntry } from "../src/tool.ts";

test("field map becomes a Pradra input contract", () => {
  const c = toInputContract({ order_id: "integer", note: "string?" });
  assert.deepEqual(c, {
    inputs: [
      { name: "order_id", type: "integer", required: true },
      { name: "note", type: "string", required: false },
    ],
  });
});

test("a pre-built contract passes through untouched", () => {
  const built = { inputs: [{ name: "a", type: "string" as const, required: true }] };
  assert.equal(toInputContract(built), built);
});

test("an unknown field type fails at definition time, not at dispatch", () => {
  assert.throws(
    // @ts-expect-error deliberately outside the whitelist
    () => toInputContract({ amount: "money" }),
    (err: unknown) => {
      assert.ok(err instanceof ContractError);
      assert.match((err as Error).message, /is not a Pradra field type/);
      return true;
    },
  );
});

test("output contracts use the outputs key", () => {
  assert.deepEqual(toOutputContract({ status: "string" }), {
    outputs: [{ name: "status", type: "string", required: true }],
  });
});

test("tool() validates the declaration and emits a manifest entry", () => {
  const t = tool({
    name: "get_order_status",
    description: "Status and ETA",
    sideEffect: "read_only",
    input: { order_id: "integer" },
    output: { status: "string" },
    handler: () => ({ status: "in_transit" }),
  });

  assert.deepEqual(toManifestEntry(t), {
    name: "get_order_status",
    description: "Status and ETA",
    input_schema: { inputs: [{ name: "order_id", type: "integer", required: true }] },
    output_schema: { outputs: [{ name: "status", type: "string", required: true }] },
    side_effect_class: "read_only",
    cost_weight: 1,
    permission: "",
  });
});

test("tool() rejects a non-snake_case name", () => {
  assert.throws(
    () =>
      tool({
        name: "Get Order Status",
        sideEffect: "read_only",
        handler: () => ({}),
      }),
    /snake_case/,
  );
});

test("tool() rejects a malformed permission", () => {
  assert.throws(
    () =>
      tool({
        name: "issue_refund",
        sideEffect: "consequential",
        permission: "manage-refund",
        handler: () => ({}),
      }),
    /action:resource/,
  );
});

test("mlTool builds a native predict backing, always read_only", () => {
  const body = mlTool({
    name: "churn_risk",
    capabilityId: "11111111-2222-3333-4444-555555555555",
    input: { tenure: "integer" },
  });
  assert.equal(body.backing, "native");
  assert.deepEqual(body.backing_ref, {
    kind: "predict",
    capability_id: "11111111-2222-3333-4444-555555555555",
  });
  // Scoring a model changes nothing in the world.
  assert.equal(body.side_effect_class, "read_only");
});
