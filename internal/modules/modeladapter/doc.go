// Package modeladapter is the LLM model adapter registry (P-140): the neutral
// layer that lets open- and closed-weight models sit side by side as backends
// for generative capabilities (P-141), selected per use case for quality, cost,
// and data sensitivity.
//
// The module owns three things:
//
//   - A per-org registry (model_adapters) of configured backends. Non-secret
//     config lives in the clear; the provider API key is sealed at rest with
//     AES-256-GCM (internal/pkg/secret, the P-085 pattern) and never appears in
//     an API response, a log line, or an audit payload.
//
//   - One neutral runtime interface, Adapter, implemented by every backend
//     (Anthropic, OpenAI, self-hosted). Switching a capability's model is an
//     adapter swap plus re-evaluation, never a caller rewrite — that is the
//     whole point of the registry. Adapters that support it also implement
//     FineTuner; a backend that cannot fine-tune does not stub it.
//
//   - Exact model-identifier pinning (capability_model_pins). A pin snapshots
//     the provider + identifier at pin time, so a generative output is always
//     traceable to a concrete model string, not "latest". A silent provider
//     upgrade is a lineage violation, so "the newest model" without a pin is
//     refused.
//
// P-140 wires the registry, the interface, the secret facility, and pinning.
// Generative capability types, prompt versioning, and the serving path are
// P-141; this package deliberately holds no prompt or generation-config
// persistence beyond what an adapter needs to answer one Generate/Embed call.
package modeladapter
