// Package connector implements the connector module (P-085): a registry of
// external data sources — PostgreSQL, MySQL, and S3-compatible object stores —
// that a workspace pulls data from, on demand or on a fixed-interval schedule,
// into dataset versions.
//
// The module owns no ingestion pipeline of its own past the pull: an adapter
// turns a source into a CSV stream, and that stream is handed to the dataset
// module's Ingest path, which stages, validates, and freezes it exactly as a
// hand-uploaded file. A connector therefore produces ordinary dataset versions
// with ordinary validation and lineage (docs/08 "connector sync (db_export)").
//
// Connection secrets (a database password, an S3 secret key) are encrypted at
// rest with AES-256-GCM (internal/pkg/secret) and never returned by the API or
// written to the audit log — docs/08 and plans/P-085 both require the secret to
// live in the secrets store, not the dataset record.
//
// See docs/08-dataset-management.md and plans/P-085-connectors.md.
package connector
