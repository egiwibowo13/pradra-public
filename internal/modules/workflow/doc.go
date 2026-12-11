// Package workflow implements the AI Workflow engine (P-121): composing
// deployed AI Capabilities into a directed acyclic graph that solves a larger
// business process — e.g. "predict failure risk; if risk is high, estimate
// remaining useful life; then create a work order in an external CMMS".
//
// Workflows orchestrate capabilities, they do not replace them. Every capability
// step is an invocation of a capability that already exists, is already
// deployed, and already has a typed contract (P-089). Because of that contract,
// the whole graph is validated at save time — required inputs satisfied, mapped
// field types compatible, conditions referencing only upstream fields — and an
// invalid definition refuses to start new runs, exactly as the P-089 deployment
// cross-check fails loudly on save rather than silently at run time.
//
// The module owns no compute plane of its own: a capability step calls the same
// prediction path the real-time endpoint uses, and an external action step calls
// a connector (P-085) that owns the credential. A run pins its workflow version
// and each capability's active deployment at start (the P-081/P-088 snapshot
// lesson), so a definition edit or a redeploy never rewrites a run in flight.
//
// See docs/future/02-ai-workflow.md and plans/P-121-ai-workflow.md.
package workflow
