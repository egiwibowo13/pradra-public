package knowledge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

const (
	// ingestTimeout bounds one ingest run so a stuck embedding provider cannot
	// leave a source in `ingesting` forever (mirrors connector's syncTimeout).
	ingestTimeout = 30 * time.Minute
	// embedBatch is how many chunks are embedded per adapter call.
	embedBatch = 64
)

// EmbeddingResolver resolves a model adapter by id so the ingest and retrieval
// paths can embed text with the source's pinned embedding model. Implemented by
// *modeladapter.Service.
type EmbeddingResolver interface {
	Resolve(ctx context.Context, adapterID uuid.UUID) (modeladapter.Adapter, *modeladapter.ModelAdapter, error)
}

// ObjectStore stores the original uploaded file so a source can be re-ingested
// without asking the developer to upload it again, and so a citation has
// something to link to. Only primitives cross the boundary, so knowledge never
// imports the storage package's types. Implemented by an adapter in cmd/aiforge
// over *storage.Client.
//
// It is optional: with no store wired, file ingest still works (extraction is
// in-memory) and simply keeps no original.
type ObjectStore interface {
	Put(ctx context.Context, key, contentType string, body []byte) error
	// PresignGet returns a time-limited URL for a stored object, used as the
	// citation link. An error here is never fatal to a search — a missing link
	// degrades a citation, it does not invalidate the answer.
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// WorkspaceOrg resolves the organization owning a workspace. A knowledge source
// is workspace-scoped but carries its org for tenant reporting, and the org is
// NOT available from the request principal (neither a JWT access token nor an
// API token carries one), so it is resolved from the workspace — the same
// `connectorWorkspaceOrgLookup` seam P-085/P-148 use. Only primitives cross, so
// this module never imports the workspace package.
type WorkspaceOrg interface {
	OrgOf(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error)
}

// CapabilityWorkspace resolves the workspace a capability belongs to, so a
// retrieval binding cannot cross the tenant boundary — a capability in workspace
// A can never be bound to a source in workspace B (docs future/05: "retrieval
// can never cross the tenant boundary"). Implemented by *ai_capability.Service.
type CapabilityWorkspace interface {
	WorkspaceOf(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error)
}

// Service owns knowledge sources: CRUD, ingest (chunk -> embed -> store), PII
// acknowledgment, and the per-capability retrieval binding.
type Service struct {
	repo    Repository
	embed   EmbeddingResolver
	capsWS  CapabilityWorkspace
	wsOrg   WorkspaceOrg
	store   ObjectStore
	rag     RAGConfig
	log     *slog.Logger
	timeout time.Duration
}

// NewService builds a Service. Collaborators are wired with the Set* methods.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, log: slog.Default(), timeout: ingestTimeout, rag: DefaultRAGConfig()}
}

func (s *Service) SetEmbeddingResolver(e EmbeddingResolver)     { s.embed = e }
func (s *Service) SetCapabilityWorkspace(c CapabilityWorkspace) { s.capsWS = c }
func (s *Service) SetObjectStore(o ObjectStore)                 { s.store = o }
func (s *Service) SetWorkspaceOrg(w WorkspaceOrg)               { s.wsOrg = w }

// SetRAGConfig overrides the retrieval budgets (AIFORGE_RAG_*).
func (s *Service) SetRAGConfig(c RAGConfig) { s.rag = c.normalized() }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── source CRUD ──────────────────────────────────────────────────────────────

// CreateSource registers a knowledge source. It does not ingest — the source is
// created in `draft` (version 0) and ingested with a separate call, so a large
// upload does not block source creation.
func (s *Service) CreateSource(ctx context.Context, in CreateSourceInput) (*Source, error) {
	in.Normalize()
	// The org comes from the WORKSPACE, not the caller: the request principal
	// carries no organization, and a caller-supplied org_id would be a claim to
	// verify rather than a fact to read.
	if in.OrgID == (uuid.UUID{}) && s.wsOrg != nil && in.WorkspaceID != (uuid.UUID{}) {
		orgID, err := s.wsOrg.OrgOf(ctx, in.WorkspaceID)
		if err != nil {
			return nil, err
		}
		in.OrgID = orgID
	}
	if d := in.Validate(); len(d) > 0 {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid knowledge source", toDetails(d)...)
	}
	// The embedding adapter must resolve now, so a source is never created
	// pointing at a missing/disabled adapter it can never ingest with.
	if s.embed != nil {
		if _, _, err := s.embed.Resolve(ctx, in.AdapterID); err != nil {
			return nil, err
		}
	}
	return s.repo.CreateSource(ctx, in)
}

// GetSource returns one source (its status/version is how a caller polls ingest).
func (s *Service) GetSource(ctx context.Context, id uuid.UUID) (*Source, error) {
	return s.repo.GetSource(ctx, id)
}

// ListSources returns a page of a workspace's sources.
func (s *Service) ListSources(ctx context.Context, p ListParams) ([]*Source, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.ListSources(ctx, p)
}

// DeleteSource soft-deletes a source, refusing while a capability still retrieves
// from it — deleting it would strand a served RAG capability.
func (s *Service) DeleteSource(ctx context.Context, id uuid.UUID) error {
	if _, err := s.repo.GetSource(ctx, id); err != nil {
		return err
	}
	bound, err := s.repo.SourceBound(ctx, id)
	if err != nil {
		return err
	}
	if bound {
		return domerr.New(domerr.CodeConflict,
			"source is bound by one or more capabilities; unbind them before deleting")
	}
	return s.repo.DeleteSource(ctx, id)
}

// Acknowledge clears a PII flag so a flagged source becomes retrievable. Only a
// currently-flagged source can be acknowledged.
func (s *Service) Acknowledge(ctx context.Context, id uuid.UUID, userID *uuid.UUID) (*Source, error) {
	return s.repo.Acknowledge(ctx, id, userID)
}

// ── ingest (async, 202) ──────────────────────────────────────────────────────

// Ingest starts an asynchronous ingest of content into a NEW source version. It
// validates, flips the source to `ingesting`, and returns immediately (202); the
// caller polls GetSource for the terminal status (`ready`, `flagged`, `failed`).
// A fresh version is written each time, so a capability pinned to an older
// version is unaffected.
func (s *Service) Ingest(ctx context.Context, in IngestInput) (*Source, error) {
	src, err := s.repo.GetSource(ctx, in.SourceID)
	if err != nil {
		return nil, err
	}
	if src.Status == StatusIngesting {
		return nil, domerr.New(domerr.CodeConflict, "an ingest is already in progress for this source")
	}
	if s.embed == nil {
		return nil, domerr.New(domerr.CodeInternal, "embedding is not configured")
	}

	// The format is decided SYNCHRONOUSLY so an unsupported upload is refused
	// with a 422 the caller can act on, instead of being accepted, going async,
	// and surfacing as a failed source minutes later.
	format := FormatText
	raw := []byte(in.Content)
	if len(in.File) > 0 {
		f, mime, derr := DetectFormat(in.Filename, in.File)
		if derr != nil {
			return nil, derr
		}
		format, raw = f, in.File
		if err := s.storeOriginal(ctx, src, in, mime); err != nil {
			return nil, err
		}
	} else if len(in.Content) == 0 {
		return nil, domerr.New(domerr.CodeInvalidInput, "content is required")
	}

	if err := s.repo.SetStatus(ctx, src.ID, StatusIngesting, ""); err != nil {
		return nil, err
	}
	src.Status = StatusIngesting

	go func() {
		bg, cancel := context.WithTimeout(context.Background(), s.timeout)
		defer cancel()
		if err := s.runIngest(bg, src, format, raw); err != nil {
			// A PDF with no text layer is not a failure of the platform: it is a
			// document that cannot be answered from. It is FLAGGED with the reason
			// so the gap is visible, and its garbage text is never embedded.
			status := StatusFailed
			if errors.Is(err, ErrTextLayerEmpty) {
				status = StatusFlagged
			} else {
				s.log.Warn("knowledge ingest failed", "source_id", src.ID, "err", err)
			}
			if serr := s.repo.SetStatus(context.Background(), src.ID, status, err.Error()); serr != nil {
				s.log.Error("knowledge: mark ingest terminal", "source_id", src.ID, "err", serr)
			}
		}
	}()
	return src, nil
}

// storeOriginal writes the uploaded bytes to object storage under a key this
// service generates. The key is NEVER taken from the caller: the bucket is
// shared across tenants, so a caller-chosen key is a cross-tenant write (the
// P-081 rule, learned there as a real bug).
func (s *Service) storeOriginal(ctx context.Context, src *Source, in IngestInput, mime string) error {
	if s.store == nil {
		return nil
	}
	key := fmt.Sprintf("knowledge/%s/%s/%s%s",
		src.WorkspaceID, src.ID, uuid.NewString(), strings.ToLower(filepath.Ext(in.Filename)))
	if err := s.store.Put(ctx, key, mime, in.File); err != nil {
		return err
	}
	return s.repo.SetFile(ctx, src.ID, fileMeta{
		StorageKey: key,
		Filename:   filepath.Base(in.Filename),
		MIME:       mime,
		Bytes:      int64(len(in.File)),
	})
}

// runIngest performs the extract -> chunk -> PII scan -> embed -> store pipeline
// for one new source version. It is synchronous and unit-testable with a fake
// repo + adapter.
func (s *Service) runIngest(ctx context.Context, src *Source, format Format, raw []byte) error {
	ex, err := Extract(format, raw)
	if err != nil {
		return err
	}
	content := ex.Text()

	version, err := s.repo.NextVersion(ctx, src.ID)
	if err != nil {
		return err
	}
	chunks := chunkPages(ex.Pages, src.ChunkSize, src.ChunkOverlap)
	if len(chunks) == 0 {
		return domerr.New(domerr.CodeInvalidInput, "content produced no chunks")
	}

	// PII scan over the whole content (not per chunk, so a match split across a
	// boundary is not missed). Findings flag the source; the flag blocks retrieval
	// until acknowledged.
	var findings []PIIFinding
	flagged := false
	if src.PIIScanEnabled {
		findings = scanPII(content)
		flagged = len(findings) > 0
	}

	adapter, _, err := s.embed.Resolve(ctx, src.AdapterID)
	if err != nil {
		return err
	}
	items := make([]chunkItem, 0, len(chunks))
	for start := 0; start < len(chunks); start += embedBatch {
		end := start + embedBatch
		if end > len(chunks) {
			end = len(chunks)
		}
		batch := chunks[start:end]
		texts := make([]string, len(batch))
		for i, c := range batch {
			texts[i] = c.Text
		}
		res, err := adapter.Embed(ctx, modeladapter.EmbedRequest{
			ModelIdentifier: src.EmbeddingModel, Inputs: texts,
		})
		if err != nil {
			return err
		}
		if len(res.Vectors) != len(batch) {
			// A short response would silently pair the wrong vector with a chunk.
			return domerr.New(domerr.CodeInternal, "embedding model returned the wrong number of vectors")
		}
		for i, c := range batch {
			items = append(items, chunkItem{
				Ordinal:    start + i,
				Content:    c.Text,
				TokenCount: estimateTokens(c.Text),
				PageNumber: c.Page,
				Embedding:  res.Vectors[i],
			})
		}
	}

	status := StatusReady
	if flagged {
		status = StatusFlagged
	}
	return s.repo.ReplaceVersion(ctx, src.ID, version, items, findings, flagged, status, ex.PageCount)
}

// ── retrieval binding ────────────────────────────────────────────────────────

// Bind sets a capability's active retrieval binding to a pinned source version.
// It enforces the tenant boundary: the source, the binding, and (when a
// capability-workspace resolver is wired) the capability must all share one
// workspace. The bound source version must be ingested and retrievable.
func (s *Service) Bind(ctx context.Context, in BindInput) (*RetrievalConfig, error) {
	in.Normalize()
	if in.CapabilityID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability_id is required")
	}
	src, err := s.repo.GetSource(ctx, in.SourceID)
	if err != nil {
		return nil, err
	}
	// Default the pin to the source's current version; otherwise the pinned
	// version must be one that has actually been ingested.
	if in.SourceVersion == 0 {
		in.SourceVersion = src.Version
	}
	if in.SourceVersion < 1 || in.SourceVersion > src.Version {
		return nil, domerr.New(domerr.CodeInvalidInput, "source_version has not been ingested")
	}
	if !src.Retrievable() {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"source is not ready for retrieval (ingest it and acknowledge any PII flag first)")
	}
	// Tenant boundary: the caller's workspace must own the source.
	if in.WorkspaceID != (uuid.UUID{}) && in.WorkspaceID != src.WorkspaceID {
		return nil, domerr.New(domerr.CodeInvalidInput, "source belongs to a different workspace")
	}
	in.WorkspaceID = src.WorkspaceID
	if s.capsWS != nil {
		capWS, err := s.capsWS.WorkspaceOf(ctx, in.CapabilityID)
		if err != nil {
			return nil, err
		}
		if capWS != src.WorkspaceID {
			// Structural prohibition: never bind across workspaces. Report not-found
			// rather than reveal another workspace's source.
			return nil, domerr.New(domerr.CodeNotFound, "source not found")
		}
	}
	return s.repo.UpsertActiveBind(ctx, in)
}

// GetConfig returns a capability's active retrieval binding.
func (s *Service) GetConfig(ctx context.Context, capabilityID uuid.UUID) (*RetrievalConfig, error) {
	return s.repo.GetActiveConfig(ctx, capabilityID)
}

// Unbind removes a capability's retrieval binding.
func (s *Service) Unbind(ctx context.Context, capabilityID uuid.UUID) error {
	return s.repo.Unbind(ctx, capabilityID)
}

func toDetails(d []Detail) []domerr.Detail {
	out := make([]domerr.Detail, 0, len(d))
	for _, x := range d {
		out = append(out, domerr.Detail{Field: x.Field, Issue: x.Issue})
	}
	return out
}
