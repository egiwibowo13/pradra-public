// Package knowledge implements the RAG embeddings store (P-143): workspace-scoped
// knowledge sources ingested (chunk -> embed -> store) into pgvector, retrieved
// as part of a generative capability version, with every retrieved chunk recorded
// as answer lineage. It is boring-where-it-matters: pgvector on the existing
// Postgres, tenant-scoped, ingested from versioned sources — not a second stateful
// service.
package knowledge

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// SourceStatus is the ingest lifecycle of a knowledge source.
type SourceStatus string

const (
	// StatusDraft is a source created but never ingested (version 0).
	StatusDraft SourceStatus = "draft"
	// StatusIngesting is an ingest in flight (chunk -> embed -> store).
	StatusIngesting SourceStatus = "ingesting"
	// StatusReady is a source whose chunks are queryable.
	StatusReady SourceStatus = "ready"
	// StatusFlagged is a source whose ingest found PII that was not acknowledged;
	// it cannot be retrieved from until acknowledged.
	StatusFlagged SourceStatus = "flagged"
	// StatusFailed is a source whose last ingest errored; last_error carries why.
	StatusFailed SourceStatus = "failed"
)

// PIIFinding is one class of personally identifiable information detected at
// ingest, with a count of matches. The matched text itself is never stored — a
// PII scan must not become a second copy of the sensitive data it flags.
type PIIFinding struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// Source is a versioned, workspace-scoped knowledge source. Re-ingesting bumps
// Version and writes a fresh generation of chunks; a capability pins an exact
// version so a source update never shifts a deployed capability under it.
type Source struct {
	ID          uuid.UUID    `json:"id"`
	OrgID       uuid.UUID    `json:"org_id"`
	WorkspaceID uuid.UUID    `json:"workspace_id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Status      SourceStatus `json:"status"`
	Version     int          `json:"version"`
	// AdapterID + EmbeddingModel pin the embedding model. Retrieval MUST embed the
	// query with the same model the chunks were embedded with, or the vectors are
	// not comparable — this pin is what guarantees that.
	AdapterID      uuid.UUID    `json:"adapter_id"`
	EmbeddingModel string       `json:"embedding_model"`
	ChunkSize      int          `json:"chunk_size"`
	ChunkOverlap   int          `json:"chunk_overlap"`
	PIIScanEnabled bool         `json:"pii_scan_enabled"`
	PIIFlagged     bool         `json:"pii_flagged"`
	PIIFindings    []PIIFinding `json:"pii_findings"`
	PIIAckAt       *time.Time   `json:"pii_acknowledged_at,omitempty"`
	PIIAckBy       *uuid.UUID   `json:"pii_acknowledged_by,omitempty"`
	ChunkCount     int          `json:"chunk_count"`
	// File origin (P-203). Empty for a source ingested from inline text. The
	// storage key is always generated server-side — it is recorded here, never
	// accepted from a caller (P-081: a caller-chosen key in a shared bucket is a
	// cross-tenant read).
	StorageKey       string `json:"storage_key,omitempty"`
	OriginalFilename string `json:"original_filename,omitempty"`
	MIME             string `json:"mime,omitempty"`
	Bytes            int64  `json:"bytes,omitempty"`
	// PageCount is 0 for an unpaginated document.
	PageCount int        `json:"page_count"`
	LastError string     `json:"last_error,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
}

// Retrievable reports whether a source can currently be retrieved from: it has
// ingested chunks and any PII flag has been acknowledged. A `flagged` source is
// deliberately not retrievable — flagged data needs explicit acknowledgment
// before it can reach a model (docs future/05 Safety: PII).
func (s *Source) Retrievable() bool {
	return s.Status == StatusReady && s.Version > 0
}

// Chunk is one stored piece of a source version with its embedding. The
// embedding vector is not carried in Go structs (it stays in Postgres); this is
// the retrieval-facing view.
type Chunk struct {
	ID            uuid.UUID `json:"id"`
	SourceID      uuid.UUID `json:"source_id"`
	SourceVersion int       `json:"source_version"`
	WorkspaceID   uuid.UUID `json:"workspace_id"`
	Ordinal       int       `json:"ordinal"`
	Content       string    `json:"content"`
	TokenCount    int       `json:"token_count"`
	// PageNumber is 1-based for a paginated document and 0 when the document has
	// no pages. A citation renders the page only when it is > 0 — 0 must never be
	// printed as "page 0", which would be a fabricated locator.
	PageNumber int `json:"page_number"`
}

// MatchKind records which retrieval pass produced a chunk. It exists so the
// merge is auditable (and testable): a chunk found by both passes is reported
// as a vector hit, because the vector score is the comparable one.
type MatchKind string

const (
	// MatchVector: nearest-neighbour cosine similarity.
	MatchVector MatchKind = "vector"
	// MatchLexical: exact-term overlap — the pass that finds part numbers,
	// error codes and chapter titles that embeddings rank poorly.
	MatchLexical MatchKind = "lexical"
	// MatchNeighbour: pulled in around a seed to restore reading order, not
	// matched on its own merits.
	MatchNeighbour MatchKind = "neighbour"
)

// ScoredChunk is a chunk returned by a search with its score in [0,1]. For a
// vector match the score is cosine similarity (1 = identical direction); for a
// lexical match it is the fraction of query terms the chunk contains; for a
// neighbour it is the seed's score decayed by distance.
type ScoredChunk struct {
	Chunk Chunk
	Score float64
	Kind  MatchKind
}

// RetrievalConfig binds a capability to a pinned source version and the
// retrieval parameters. One active binding per capability (mirrors the single
// active prompt version).
type RetrievalConfig struct {
	ID            uuid.UUID `json:"id"`
	CapabilityID  uuid.UUID `json:"capability_id"`
	WorkspaceID   uuid.UUID `json:"workspace_id"`
	SourceID      uuid.UUID `json:"source_id"`
	SourceVersion int       `json:"source_version"`
	TopK          int       `json:"top_k"`
	MinScore      float64   `json:"min_score"`
	// Hybrid and ContextWindow are the P-203 additions, both defaulting off so a
	// binding made before that plan keeps returning exactly the same chunks.
	Hybrid        bool       `json:"hybrid"`
	ContextWindow int        `json:"context_window"`
	Active        bool       `json:"active"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	CreatedBy     *uuid.UUID `json:"created_by,omitempty"`
}

// CreateSourceInput is the validated input for registering a knowledge source.
type CreateSourceInput struct {
	OrgID          uuid.UUID
	WorkspaceID    uuid.UUID
	Name           string
	Description    string
	AdapterID      uuid.UUID
	EmbeddingModel string
	ChunkSize      int
	ChunkOverlap   int
	PIIScanEnabled bool
	CreatedBy      *uuid.UUID
}

// Normalize applies chunking defaults and trims text fields.
func (in *CreateSourceInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.EmbeddingModel = strings.TrimSpace(in.EmbeddingModel)
	if in.ChunkSize <= 0 {
		in.ChunkSize = 1000
	}
	if in.ChunkOverlap < 0 {
		in.ChunkOverlap = 0
	}
	if in.ChunkOverlap >= in.ChunkSize {
		in.ChunkOverlap = in.ChunkSize / 10
	}
}

// Validate checks required fields after Normalize.
func (in CreateSourceInput) Validate() []Detail {
	var d []Detail
	if in.WorkspaceID == (uuid.UUID{}) {
		d = append(d, Detail{Field: "workspace_id", Issue: "workspace_id is required"})
	}
	if in.OrgID == (uuid.UUID{}) {
		d = append(d, Detail{Field: "org_id", Issue: "org_id is required"})
	}
	if in.Name == "" {
		d = append(d, Detail{Field: "name", Issue: "name is required"})
	}
	if len(in.Name) > 128 {
		d = append(d, Detail{Field: "name", Issue: "name must be at most 128 characters"})
	}
	if in.AdapterID == (uuid.UUID{}) {
		d = append(d, Detail{Field: "adapter_id", Issue: "adapter_id is required"})
	}
	if in.EmbeddingModel == "" {
		d = append(d, Detail{Field: "embedding_model", Issue: "embedding_model is required"})
	}
	return d
}

// IngestInput carries the content to ingest into a new source version, as
// either inline text (Content) or an uploaded file (File + Filename). A file is
// format-detected and refused synchronously when unsupported, then stored
// verbatim and extracted asynchronously.
type IngestInput struct {
	SourceID uuid.UUID
	Content  string
	File     []byte
	Filename string
}

// SearchMode selects the retrieval budget. `comprehensive` widens the neighbour
// window and the chunk cap for a question that asks for a whole procedure
// rather than a single fact.
type SearchMode string

const (
	SearchNormal        SearchMode = "normal"
	SearchComprehensive SearchMode = "comprehensive"
)

// Valid reports whether m is a known mode. An unknown mode is normalized to
// SearchNormal rather than refused — a model picking a mode it invented should
// get the safe budget, not an error it must recover from.
func (m SearchMode) Valid() bool { return m == SearchNormal || m == SearchComprehensive }

// SearchInput is one document search over a pinned source version.
type SearchInput struct {
	SourceID      uuid.UUID
	SourceVersion int
	// WorkspaceID, when set, is the tenant the caller is allowed to read. A
	// source outside it answers not-found — never "empty results", which would
	// let a caller probe for the existence of another workspace's source.
	WorkspaceID uuid.UUID
	Query       string
	Mode        SearchMode
	TopK        int
	MinScore    float64
	// Hybrid enables the lexical pass. Off = the P-143 vector-only behaviour,
	// byte for byte.
	Hybrid bool
	// ContextWindow is how many neighbours to pull on each side of a seed. 0 =
	// seeds only.
	ContextWindow int
}

// BindInput binds a capability to a source version for retrieval.
type BindInput struct {
	CapabilityID  uuid.UUID
	WorkspaceID   uuid.UUID
	SourceID      uuid.UUID
	SourceVersion int
	TopK          int
	MinScore      float64
	Hybrid        bool
	ContextWindow int
	CreatedBy     *uuid.UUID
}

// Normalize applies retrieval defaults.
func (in *BindInput) Normalize() {
	if in.TopK <= 0 {
		in.TopK = 4
	}
	if in.TopK > 50 {
		in.TopK = 50
	}
	if in.MinScore < 0 {
		in.MinScore = 0
	}
	if in.MinScore > 1 {
		in.MinScore = 1
	}
	if in.ContextWindow < 0 {
		in.ContextWindow = 0
	}
	// Matches the migration's CHECK: a runaway window would drag a whole
	// document into the prompt one neighbour at a time.
	if in.ContextWindow > 10 {
		in.ContextWindow = 10
	}
}

// Detail is a field-level validation issue, mirroring domerr.Detail so handlers
// can render 422 details uniformly.
type Detail struct {
	Field string `json:"field"`
	Issue string `json:"issue"`
}

// ListParams paginates a workspace's knowledge sources.
type ListParams struct {
	WorkspaceID uuid.UUID
	Page        int
	PageSize    int
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
