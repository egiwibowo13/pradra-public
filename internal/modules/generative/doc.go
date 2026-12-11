// Package generative implements generative capability types and prompt
// versioning (P-141): text_generation, summarization, extraction, and embedding
// capabilities backed by an LLM adapter (P-140) plus a versioned prompt.
//
// A prompt is part of the capability configuration and versioned with it: any
// change to the template, system text, or generation config is a new immutable
// version, one of which is active (serving) at a time. Placeholders in a
// template bind to declared input fields and are validated at save (P-089
// posture) — a prompt referencing a field the contract does not carry can never
// deploy. User input flows only into placeholder holes, never into template
// structure, which is the prompt-injection separation.
//
// Serving reuses POST /api/v1/predict/{capability}: the prediction dispatcher
// routes a generative capability here on its type, so a REST consumer cannot
// tell a classifier from an LLM (Preserve the Contract). Extraction output is
// validated against the output contract before returning — an ill-typed or
// missing field becomes an explicit null, and non-structured output is a
// structured error, never a guessed field.
//
// The module owns prompts and the generative serving path only. Model adapters
// and pins are P-140 (modeladapter); evaluation (the deploy gate) is P-142; RAG
// is P-143 — all out of scope here.
package generative
