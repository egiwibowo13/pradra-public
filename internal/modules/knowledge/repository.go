package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// chunkItem is one chunk to persist with its embedding vector.
type chunkItem struct {
	Ordinal    int
	Content    string
	TokenCount int
	PageNumber int
	Embedding  []float64
}

// fileMeta records where the original uploaded bytes live. The key is produced
// server-side by the service; the repository only persists it.
type fileMeta struct {
	StorageKey string
	Filename   string
	MIME       string
	Bytes      int64
}

// Repository is the persistence boundary for knowledge sources, chunks, and
// retrieval bindings.
type Repository interface {
	CreateSource(ctx context.Context, in CreateSourceInput) (*Source, error)
	GetSource(ctx context.Context, id uuid.UUID) (*Source, error)
	ListSources(ctx context.Context, p ListParams) ([]*Source, int, error)
	DeleteSource(ctx context.Context, id uuid.UUID) error
	// SetStatus updates a source's status and last_error in one write.
	SetStatus(ctx context.Context, id uuid.UUID, status SourceStatus, lastError string) error
	// ReplaceVersion writes a fresh generation of chunks for a source as a new
	// version atomically, then finalizes the source row (version, chunk_count,
	// status, PII findings). Old versions' chunks are left in place so a pinned
	// retrieval config keeps resolving.
	ReplaceVersion(ctx context.Context, id uuid.UUID, version int, items []chunkItem, findings []PIIFinding, flagged bool, status SourceStatus, pageCount int) error
	// SetFile records the stored original file for a source.
	SetFile(ctx context.Context, id uuid.UUID, f fileMeta) error
	// NextVersion returns version+1 for a source under a row lock.
	NextVersion(ctx context.Context, id uuid.UUID) (int, error)
	// Acknowledge clears a PII flag: the source becomes ready and the ack is
	// recorded. Refused (not-found) if the source is not currently flagged.
	Acknowledge(ctx context.Context, id uuid.UUID, userID *uuid.UUID) (*Source, error)

	// Search returns the top-k chunks of a pinned source version by cosine
	// similarity to queryVec, scoped to the workspace. Because a source_id maps to
	// exactly one workspace, this can never return another workspace's chunks.
	Search(ctx context.Context, sourceID uuid.UUID, sourceVersion int, workspaceID uuid.UUID, queryVec []float64, topK int) ([]ScoredChunk, error)
	// SearchLexical returns candidate chunks of the SAME pinned version whose
	// text contains any of the query terms, so an exact rare token (a part
	// number, an error code) is findable even when its embedding ranks poorly.
	// Scoring is done in Go from the returned text — the SQL side only filters.
	SearchLexical(ctx context.Context, sourceID uuid.UUID, sourceVersion int, workspaceID uuid.UUID, terms []string, limit int) ([]Chunk, error)
	// Neighbours returns the chunks of one pinned version whose ordinal falls in
	// [lo, hi]. The tenant filter is IDENTICAL to Search's: expanding context
	// must never widen access.
	Neighbours(ctx context.Context, sourceID uuid.UUID, sourceVersion int, workspaceID uuid.UUID, lo, hi int) ([]Chunk, error)

	UpsertActiveBind(ctx context.Context, in BindInput) (*RetrievalConfig, error)
	GetActiveConfig(ctx context.Context, capabilityID uuid.UUID) (*RetrievalConfig, error)
	Unbind(ctx context.Context, capabilityID uuid.UUID) error
	// SourceBound reports whether any retrieval config references a source, so a
	// bound source is not deleted out from under a capability.
	SourceBound(ctx context.Context, sourceID uuid.UUID) (bool, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

const sourceCols = `id, org_id, workspace_id, name, description, status, version,
adapter_id, embedding_model, chunk_size, chunk_overlap, pii_scan_enabled, pii_flagged,
pii_findings, pii_acknowledged_at, pii_acknowledged_by, chunk_count, last_error,
storage_key, original_filename, mime, bytes, page_count,
created_at, updated_at, created_by`

func scanSource(row pgx.Row) (*Source, error) {
	s := &Source{}
	var findings []byte
	if err := row.Scan(
		&s.ID, &s.OrgID, &s.WorkspaceID, &s.Name, &s.Description, &s.Status, &s.Version,
		&s.AdapterID, &s.EmbeddingModel, &s.ChunkSize, &s.ChunkOverlap, &s.PIIScanEnabled, &s.PIIFlagged,
		&findings, &s.PIIAckAt, &s.PIIAckBy, &s.ChunkCount, &s.LastError,
		&s.StorageKey, &s.OriginalFilename, &s.MIME, &s.Bytes, &s.PageCount,
		&s.CreatedAt, &s.UpdatedAt, &s.CreatedBy,
	); err != nil {
		return nil, err
	}
	if len(findings) > 0 && string(findings) != "null" {
		if err := json.Unmarshal(findings, &s.PIIFindings); err != nil {
			return nil, fmt.Errorf("knowledge: decode pii_findings: %w", err)
		}
	}
	return s, nil
}

func mapDBError(err error, conflictMsg, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return domerr.New(domerr.CodeConflict, conflictMsg)
		case "23503":
			return domerr.New(domerr.CodeNotFound, notFoundMsg)
		}
	}
	return err
}

func (r *repo) CreateSource(ctx context.Context, in CreateSourceInput) (*Source, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO knowledge_sources
  (org_id, workspace_id, name, description, adapter_id, embedding_model, chunk_size, chunk_overlap, pii_scan_enabled, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING `+sourceCols,
		in.OrgID, in.WorkspaceID, in.Name, in.Description, in.AdapterID, in.EmbeddingModel,
		in.ChunkSize, in.ChunkOverlap, in.PIIScanEnabled, in.CreatedBy)
	s, err := scanSource(row)
	if err != nil {
		return nil, mapDBError(err, "knowledge source already exists", "workspace not found")
	}
	return s, nil
}

func (r *repo) GetSource(ctx context.Context, id uuid.UUID) (*Source, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+sourceCols+` FROM knowledge_sources WHERE id = $1 AND deleted_at IS NULL`, id)
	s, err := scanSource(row)
	if err != nil {
		return nil, mapDBError(err, "", "knowledge source not found")
	}
	return s, nil
}

func (r *repo) ListSources(ctx context.Context, p ListParams) ([]*Source, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+sourceCols+`
FROM knowledge_sources
WHERE workspace_id = $1 AND deleted_at IS NULL
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.WorkspaceID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Source
	for rows.Next() {
		s, err := scanSource(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM knowledge_sources WHERE workspace_id = $1 AND deleted_at IS NULL`,
		p.WorkspaceID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) DeleteSource(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE knowledge_sources SET deleted_at = now(), updated_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("knowledge: delete source: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "knowledge source not found")
	}
	return nil
}

func (r *repo) SetStatus(ctx context.Context, id uuid.UUID, status SourceStatus, lastError string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE knowledge_sources SET status = $2, last_error = $3, updated_at = now() WHERE id = $1`,
		id, status, lastError)
	if err != nil {
		return fmt.Errorf("knowledge: set status: %w", err)
	}
	return nil
}

func (r *repo) NextVersion(ctx context.Context, id uuid.UUID) (int, error) {
	var cur int
	err := r.pool.QueryRow(ctx,
		`SELECT version FROM knowledge_sources WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&cur)
	if err != nil {
		return 0, mapDBError(err, "", "knowledge source not found")
	}
	return cur + 1, nil
}

func (r *repo) ReplaceVersion(ctx context.Context, id uuid.UUID, version int, items []chunkItem, findings []PIIFinding, flagged bool, status SourceStatus, pageCount int) error {
	fjson, err := json.Marshal(orEmptyFindings(findings))
	if err != nil {
		return fmt.Errorf("knowledge: encode findings: %w", err)
	}
	return r.pool.InTx(ctx, func(tx pgx.Tx) error {
		src, err := scanSourceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, it := range items {
			if _, err := tx.Exec(ctx, `
INSERT INTO knowledge_chunks (source_id, source_version, workspace_id, ordinal, content, token_count, page_number, embedding)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::vector)`,
				id, version, src.WorkspaceID, it.Ordinal, it.Content, it.TokenCount, it.PageNumber,
				vecString(it.Embedding)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `
UPDATE knowledge_sources
SET version = $2, chunk_count = $3, status = $4, pii_flagged = $5, pii_findings = $6::jsonb,
    page_count = $7, last_error = '', pii_acknowledged_at = NULL, pii_acknowledged_by = NULL,
    updated_at = now()
WHERE id = $1`, id, version, len(items), status, flagged, string(fjson), pageCount)
		return err
	})
}

func (r *repo) SetFile(ctx context.Context, id uuid.UUID, f fileMeta) error {
	_, err := r.pool.Exec(ctx, `
UPDATE knowledge_sources
SET storage_key = $2, original_filename = $3, mime = $4, bytes = $5, updated_at = now()
WHERE id = $1`, id, f.StorageKey, f.Filename, f.MIME, f.Bytes)
	if err != nil {
		return fmt.Errorf("knowledge: set file: %w", err)
	}
	return nil
}

func scanSourceTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*Source, error) {
	row := tx.QueryRow(ctx, `SELECT `+sourceCols+` FROM knowledge_sources WHERE id = $1`, id)
	s, err := scanSource(row)
	if err != nil {
		return nil, mapDBError(err, "", "knowledge source not found")
	}
	return s, nil
}

func (r *repo) Acknowledge(ctx context.Context, id uuid.UUID, userID *uuid.UUID) (*Source, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE knowledge_sources
SET status = 'ready', pii_acknowledged_at = now(), pii_acknowledged_by = $2, updated_at = now()
-- The pii_flagged predicate is load-bearing, not redundant: P-203 reuses the
-- flagged status for a PDF with no text layer, and acknowledging THAT would mark
-- a source of garbage as fit to serve. Only a PII flag is a human's to accept.
WHERE id = $1 AND status = 'flagged' AND pii_flagged AND deleted_at IS NULL
RETURNING `+sourceCols, id, userID)
	s, err := scanSource(row)
	if err != nil {
		return nil, mapDBError(err, "", "no flagged knowledge source to acknowledge")
	}
	return s, nil
}

// chunkCols is the retrieval-facing chunk projection, shared by all three
// chunk reads so a neighbour and a seed are scanned identically.
const chunkCols = `id, source_id, source_version, workspace_id, ordinal, content, token_count, page_number`

func scanChunk(rows pgx.Rows, c *Chunk, extra ...any) error {
	dst := []any{&c.ID, &c.SourceID, &c.SourceVersion, &c.WorkspaceID,
		&c.Ordinal, &c.Content, &c.TokenCount, &c.PageNumber}
	return rows.Scan(append(dst, extra...)...)
}

func (r *repo) Search(ctx context.Context, sourceID uuid.UUID, sourceVersion int, workspaceID uuid.UUID, queryVec []float64, topK int) ([]ScoredChunk, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+chunkCols+`,
       1 - (embedding <=> $4::vector) AS score
FROM knowledge_chunks
WHERE source_id = $1 AND source_version = $2 AND workspace_id = $3
ORDER BY embedding <=> $4::vector
LIMIT $5`, sourceID, sourceVersion, workspaceID, vecString(queryVec), topK)
	if err != nil {
		return nil, fmt.Errorf("knowledge: search: %w", err)
	}
	defer rows.Close()
	var out []ScoredChunk
	for rows.Next() {
		var c Chunk
		var score float64
		if err := scanChunk(rows, &c, &score); err != nil {
			return nil, err
		}
		out = append(out, ScoredChunk{Chunk: c, Score: score, Kind: MatchVector})
	}
	return out, rows.Err()
}

func (r *repo) SearchLexical(ctx context.Context, sourceID uuid.UUID, sourceVersion int, workspaceID uuid.UUID, terms []string, limit int) ([]Chunk, error) {
	if len(terms) == 0 {
		return nil, nil
	}
	// 'simple' (no stemming dictionary) on both sides, matching the GIN index in
	// migration 0052: exact rare tokens are the entire point of this pass, and a
	// stemmer is what destroys them. The query is an OR of the terms, so a chunk
	// carrying ONE rare token still surfaces; how well it matches is scored in Go
	// from the returned text, which keeps the ranking rule testable without a DB.
	tsquery := strings.Join(terms, " | ")
	rows, err := r.pool.Query(ctx, `
SELECT `+chunkCols+`
FROM knowledge_chunks
WHERE source_id = $1 AND source_version = $2 AND workspace_id = $3
  AND to_tsvector('simple', content) @@ to_tsquery('simple', $4)
ORDER BY ts_rank(to_tsvector('simple', content), to_tsquery('simple', $4)) DESC, ordinal
LIMIT $5`, sourceID, sourceVersion, workspaceID, tsquery, limit)
	if err != nil {
		return nil, fmt.Errorf("knowledge: lexical search: %w", err)
	}
	defer rows.Close()
	return collectChunks(rows)
}

func (r *repo) Neighbours(ctx context.Context, sourceID uuid.UUID, sourceVersion int, workspaceID uuid.UUID, lo, hi int) ([]Chunk, error) {
	// The WHERE clause is deliberately the same triple as Search: a neighbour is
	// pulled from exactly one (source, version, workspace) and can never reach
	// past it.
	rows, err := r.pool.Query(ctx, `
SELECT `+chunkCols+`
FROM knowledge_chunks
WHERE source_id = $1 AND source_version = $2 AND workspace_id = $3
  AND ordinal BETWEEN $4 AND $5
ORDER BY ordinal`, sourceID, sourceVersion, workspaceID, lo, hi)
	if err != nil {
		return nil, fmt.Errorf("knowledge: neighbours: %w", err)
	}
	defer rows.Close()
	return collectChunks(rows)
}

func collectChunks(rows pgx.Rows) ([]Chunk, error) {
	var out []Chunk
	for rows.Next() {
		var c Chunk
		if err := scanChunk(rows, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const retrievalCols = `id, capability_id, workspace_id, source_id, source_version,
top_k, min_score, hybrid, context_window, active, created_at, updated_at, created_by`

func scanConfig(row pgx.Row) (*RetrievalConfig, error) {
	c := &RetrievalConfig{}
	if err := row.Scan(
		&c.ID, &c.CapabilityID, &c.WorkspaceID, &c.SourceID, &c.SourceVersion,
		&c.TopK, &c.MinScore, &c.Hybrid, &c.ContextWindow, &c.Active,
		&c.CreatedAt, &c.UpdatedAt, &c.CreatedBy,
	); err != nil {
		return nil, err
	}
	return c, nil
}

func (r *repo) UpsertActiveBind(ctx context.Context, in BindInput) (*RetrievalConfig, error) {
	var out *RetrievalConfig
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		// Only one active binding per capability: clear the current one before
		// inserting the new active row (the partial unique index enforces this).
		if _, err := tx.Exec(ctx,
			`DELETE FROM capability_retrieval_configs WHERE capability_id = $1`, in.CapabilityID); err != nil {
			return err
		}
		row := tx.QueryRow(ctx, `
INSERT INTO capability_retrieval_configs
  (capability_id, workspace_id, source_id, source_version, top_k, min_score, hybrid, context_window, active, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, true, $9)
RETURNING `+retrievalCols,
			in.CapabilityID, in.WorkspaceID, in.SourceID, in.SourceVersion, in.TopK, in.MinScore,
			in.Hybrid, in.ContextWindow, in.CreatedBy)
		c, err := scanConfig(row)
		if err != nil {
			return err
		}
		out = c
		return nil
	})
	if err != nil {
		return nil, mapDBError(err, "retrieval binding already exists", "source not found")
	}
	return out, nil
}

func (r *repo) GetActiveConfig(ctx context.Context, capabilityID uuid.UUID) (*RetrievalConfig, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+retrievalCols+` FROM capability_retrieval_configs WHERE capability_id = $1 AND active`,
		capabilityID)
	c, err := scanConfig(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability has no active retrieval binding")
	}
	return c, nil
}

func (r *repo) Unbind(ctx context.Context, capabilityID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM capability_retrieval_configs WHERE capability_id = $1`, capabilityID)
	if err != nil {
		return fmt.Errorf("knowledge: unbind: %w", err)
	}
	return nil
}

func (r *repo) SourceBound(ctx context.Context, sourceID uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM capability_retrieval_configs WHERE source_id = $1)`, sourceID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("knowledge: source bound: %w", err)
	}
	return exists, nil
}

// vecString encodes an embedding as the pgvector text form `[1,2,3]`, cast to
// `vector` in SQL. pgx has no native vector codec, so text is the portable path.
func vecString(v []float64) string {
	if len(v) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, f := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
	}
	b.WriteByte(']')
	return b.String()
}

func orEmptyFindings(f []PIIFinding) []PIIFinding {
	if f == nil {
		return []PIIFinding{}
	}
	return f
}
