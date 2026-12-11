// Package agenttool implements the Agent Tool Registry (P-160): org-scoped,
// typed, side-effect-classified functions an agent capability (P-161) may
// call, plus the explicit per-capability allowlist and the control-plane
// dispatch seam.
//
// The model runtime can REQUEST a tool call; only this module EXECUTES one.
// Dispatch validates the allowlist, the args against the tool's input schema,
// the invoker's RBAC permission, and the side-effect gate before any backing
// runs — a failed check is returned as a typed, observable outcome for the
// agent loop, never executed as a guess. Backings:
//
//   - native:    platform functions (predict another capability through the
//     contract-validated prediction path; dataset statistics).
//   - connector: a P-085 connector sync — credentials never leave the
//     connector module and never appear in tool output.
//   - plugin:    org plugins (P-122), validated at save; execution is deferred
//     until the isolated plugin runtime grows a tool op (the P-144
//     "gate enforced, backend pending" posture).
//
// See docs/future/06-ai-agent-support.md and plans/P-160-agent-tool-registry.md.
package agenttool
