// Package knowledge is the RAG embeddings store (P-143).
//
// A knowledge source is workspace-scoped and versioned. Ingest runs
// chunk -> optional PII scan -> embed (via a pinned model adapter) -> store into
// pgvector, writing a fresh chunk generation per version so a capability can pin
// an exact source version. A capability's active retrieval binding names a pinned
// (source, version) plus top-k and a similarity floor; at serving time the
// generative predictor calls Retrieve, which embeds the query with the SAME model
// the chunks used, searches the pinned version scoped to its workspace, and
// returns a context block (framed as data, never instructions) plus the chunk
// lineage recorded in prediction history.
//
// Tenant safety is structural: a retrieval binding must share the source's
// workspace, and because a source_id maps to exactly one workspace, a query can
// never reach another workspace's chunks. A PII-flagged source cannot be
// retrieved from until acknowledged.
package knowledge
