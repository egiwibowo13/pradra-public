package knowledge

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	"github.com/aiforge/aiforge/internal/modules/prediction"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ── fakes ────────────────────────────────────────────────────────────────────

// fakeAdapter is a deterministic offline embedder: it hashes each input into a
// small fixed-dim vector so ingest and retrieval run with no real provider.
type fakeAdapter struct{ dim int }

func (fakeAdapter) Provider() modeladapter.Provider { return modeladapter.Provider("selfhosted") }
func (fakeAdapter) Generate(context.Context, modeladapter.GenerateRequest) (modeladapter.GenerateResult, error) {
	return modeladapter.GenerateResult{}, nil
}
func (a fakeAdapter) Embed(_ context.Context, req modeladapter.EmbedRequest) (modeladapter.EmbedResult, error) {
	dim := a.dim
	if dim == 0 {
		dim = 3
	}
	out := make([][]float64, len(req.Inputs))
	for i, s := range req.Inputs {
		v := make([]float64, dim)
		for j := 0; j < dim; j++ {
			var sum float64
			for k, r := range s {
				if k%dim == j {
					sum += float64(r)
				}
			}
			v[j] = sum
		}
		out[i] = v
	}
	return modeladapter.EmbedResult{ModelIdentifier: req.ModelIdentifier, Vectors: out}, nil
}

type fakeResolver struct {
	adapter modeladapter.Adapter
	err     error
}

func (f fakeResolver) Resolve(context.Context, uuid.UUID) (modeladapter.Adapter, *modeladapter.ModelAdapter, error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	return f.adapter, &modeladapter.ModelAdapter{}, nil
}

type fakeCapWS struct{ ws map[uuid.UUID]uuid.UUID }

func (f fakeCapWS) WorkspaceOf(_ context.Context, id uuid.UUID) (uuid.UUID, error) {
	ws, ok := f.ws[id]
	if !ok {
		return uuid.UUID{}, domerr.New(domerr.CodeNotFound, "capability not found")
	}
	return ws, nil
}

// fakeRepo is an in-memory Repository recording the last ReplaceVersion + Search.
type fakeRepo struct {
	sources map[uuid.UUID]*Source
	configs map[uuid.UUID]*RetrievalConfig
	// recorded ReplaceVersion
	lastItems     []chunkItem
	lastFlagged   bool
	lastStatus    SourceStatus
	lastVersion   int
	lastPageCount int
	// canned Search result + recorded args
	searchResult   []ScoredChunk
	searchSource   uuid.UUID
	searchVersion  int
	searchWorkspce uuid.UUID
	// lexical pass + neighbour expansion (P-203)
	lexicalResult []Chunk
	lexicalTerms  []string
	// chunks addressable by (source, version, workspace) for Neighbours; the
	// key is deliberately the full tenant triple so a test can prove expansion
	// never reaches outside it.
	neighbourRows  map[neighbourKey][]Chunk
	neighbourCalls []neighbourKey
	files          map[uuid.UUID]fileMeta
}

type neighbourKey struct {
	source    uuid.UUID
	version   int
	workspace uuid.UUID
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		sources:       map[uuid.UUID]*Source{},
		configs:       map[uuid.UUID]*RetrievalConfig{},
		neighbourRows: map[neighbourKey][]Chunk{},
		files:         map[uuid.UUID]fileMeta{},
	}
}

func (r *fakeRepo) CreateSource(_ context.Context, in CreateSourceInput) (*Source, error) {
	s := &Source{ID: uuid.New(), OrgID: in.OrgID, WorkspaceID: in.WorkspaceID, Name: in.Name,
		Status: StatusDraft, Version: 0, AdapterID: in.AdapterID, EmbeddingModel: in.EmbeddingModel,
		ChunkSize: in.ChunkSize, ChunkOverlap: in.ChunkOverlap, PIIScanEnabled: in.PIIScanEnabled}
	r.sources[s.ID] = s
	return s, nil
}
func (r *fakeRepo) GetSource(_ context.Context, id uuid.UUID) (*Source, error) {
	s, ok := r.sources[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "knowledge source not found")
	}
	return s, nil
}
func (r *fakeRepo) ListSources(context.Context, ListParams) ([]*Source, int, error) {
	return nil, 0, nil
}
func (r *fakeRepo) DeleteSource(_ context.Context, id uuid.UUID) error {
	delete(r.sources, id)
	return nil
}
func (r *fakeRepo) SetStatus(_ context.Context, id uuid.UUID, st SourceStatus, _ string) error {
	if s, ok := r.sources[id]; ok {
		s.Status = st
	}
	return nil
}
func (r *fakeRepo) NextVersion(_ context.Context, id uuid.UUID) (int, error) {
	return r.sources[id].Version + 1, nil
}
func (r *fakeRepo) ReplaceVersion(_ context.Context, id uuid.UUID, version int, items []chunkItem, findings []PIIFinding, flagged bool, status SourceStatus, pageCount int) error {
	r.lastItems, r.lastFlagged, r.lastStatus, r.lastVersion = items, flagged, status, version
	r.lastPageCount = pageCount
	if s, ok := r.sources[id]; ok {
		s.Version = version
		s.Status = status
		s.PIIFlagged = flagged
		s.PIIFindings = findings
		s.ChunkCount = len(items)
	}
	return nil
}
func (r *fakeRepo) Acknowledge(_ context.Context, id uuid.UUID, _ *uuid.UUID) (*Source, error) {
	s, ok := r.sources[id]
	if !ok || s.Status != StatusFlagged {
		return nil, domerr.New(domerr.CodeNotFound, "no flagged knowledge source to acknowledge")
	}
	s.Status = StatusReady
	return s, nil
}
func (r *fakeRepo) Search(_ context.Context, sourceID uuid.UUID, version int, ws uuid.UUID, _ []float64, _ int) ([]ScoredChunk, error) {
	r.searchSource, r.searchVersion, r.searchWorkspce = sourceID, version, ws
	return r.searchResult, nil
}
func (r *fakeRepo) SearchLexical(_ context.Context, sourceID uuid.UUID, version int, ws uuid.UUID, terms []string, _ int) ([]Chunk, error) {
	r.lexicalTerms = terms
	// Mirror the SQL filter: only rows of the requested tenant triple exist.
	var out []Chunk
	for _, c := range r.lexicalResult {
		if c.SourceID == sourceID && c.SourceVersion == version && c.WorkspaceID == ws {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *fakeRepo) Neighbours(_ context.Context, sourceID uuid.UUID, version int, ws uuid.UUID, lo, hi int) ([]Chunk, error) {
	k := neighbourKey{sourceID, version, ws}
	r.neighbourCalls = append(r.neighbourCalls, k)
	var out []Chunk
	for _, c := range r.neighbourRows[k] {
		if c.Ordinal >= lo && c.Ordinal <= hi {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *fakeRepo) SetFile(_ context.Context, id uuid.UUID, f fileMeta) error {
	r.files[id] = f
	if s, ok := r.sources[id]; ok {
		s.StorageKey, s.OriginalFilename, s.MIME, s.Bytes = f.StorageKey, f.Filename, f.MIME, f.Bytes
	}
	return nil
}

func (r *fakeRepo) UpsertActiveBind(_ context.Context, in BindInput) (*RetrievalConfig, error) {
	c := &RetrievalConfig{ID: uuid.New(), CapabilityID: in.CapabilityID, WorkspaceID: in.WorkspaceID,
		SourceID: in.SourceID, SourceVersion: in.SourceVersion, TopK: in.TopK, MinScore: in.MinScore,
		Hybrid: in.Hybrid, ContextWindow: in.ContextWindow, Active: true}
	r.configs[in.CapabilityID] = c
	return c, nil
}
func (r *fakeRepo) GetActiveConfig(_ context.Context, capID uuid.UUID) (*RetrievalConfig, error) {
	c, ok := r.configs[capID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "capability has no active retrieval binding")
	}
	return c, nil
}
func (r *fakeRepo) Unbind(_ context.Context, capID uuid.UUID) error {
	delete(r.configs, capID)
	return nil
}
func (r *fakeRepo) SourceBound(_ context.Context, sourceID uuid.UUID) (bool, error) {
	for _, c := range r.configs {
		if c.SourceID == sourceID {
			return true, nil
		}
	}
	return false, nil
}

func newSvc(repo *fakeRepo) *Service {
	s := NewService(repo)
	s.SetEmbeddingResolver(fakeResolver{adapter: fakeAdapter{}})
	return s
}

// ── chunking ─────────────────────────────────────────────────────────────────

func TestChunkText(t *testing.T) {
	if got := chunkText("", 100, 10); got != nil {
		t.Fatalf("empty content should chunk to nil, got %v", got)
	}
	text := strings.Repeat("word ", 500) // 2500 chars
	chunks := chunkText(text, 200, 40)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	// Deterministic: same input -> same chunks.
	again := chunkText(text, 200, 40)
	if len(again) != len(chunks) {
		t.Fatalf("chunking not deterministic: %d vs %d", len(chunks), len(again))
	}
	for i := range chunks {
		if chunks[i] != again[i] {
			t.Fatalf("chunk %d differs across runs", i)
		}
	}
	// Short content -> single chunk.
	if got := chunkText("hello world", 1000, 100); len(got) != 1 {
		t.Fatalf("short content should be one chunk, got %d", len(got))
	}
}

// ── PII ──────────────────────────────────────────────────────────────────────

func TestScanPII(t *testing.T) {
	if f := scanPII("nothing sensitive here"); f != nil {
		t.Fatalf("expected no findings, got %v", f)
	}
	f := scanPII("reach me at jane.doe@example.com or 555-12-3456")
	kinds := map[string]int{}
	for _, x := range f {
		kinds[x.Kind] = x.Count
	}
	if kinds["email"] != 1 {
		t.Fatalf("expected 1 email, got %v", kinds)
	}
	if kinds["ssn"] != 1 {
		t.Fatalf("expected 1 ssn, got %v", kinds)
	}
}

// ── ingest pipeline ──────────────────────────────────────────────────────────

func TestRunIngestStoresChunksReady(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	src, _ := repo.CreateSource(context.Background(), CreateSourceInput{
		WorkspaceID: uuid.New(), Name: "n", AdapterID: uuid.New(), EmbeddingModel: "m",
		ChunkSize: 200, ChunkOverlap: 20,
	})
	err := svc.runIngest(context.Background(), src, FormatText, []byte(strings.Repeat("alpha beta ", 100)))
	if err != nil {
		t.Fatalf("runIngest: %v", err)
	}
	if len(repo.lastItems) == 0 {
		t.Fatal("expected chunks stored")
	}
	if repo.lastStatus != StatusReady {
		t.Fatalf("expected ready, got %s", repo.lastStatus)
	}
	if repo.lastVersion != 1 {
		t.Fatalf("expected version 1, got %d", repo.lastVersion)
	}
	for i, it := range repo.lastItems {
		if len(it.Embedding) == 0 {
			t.Fatalf("chunk %d has no embedding", i)
		}
		if it.Ordinal != i {
			t.Fatalf("chunk %d ordinal %d", i, it.Ordinal)
		}
	}
}

func TestRunIngestPIIFlags(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	src, _ := repo.CreateSource(context.Background(), CreateSourceInput{
		WorkspaceID: uuid.New(), Name: "n", AdapterID: uuid.New(), EmbeddingModel: "m",
		ChunkSize: 200, ChunkOverlap: 20, PIIScanEnabled: true,
	})
	err := svc.runIngest(context.Background(), src, FormatText, []byte("contact admin@corp.com for access"))
	if err != nil {
		t.Fatalf("runIngest: %v", err)
	}
	if !repo.lastFlagged || repo.lastStatus != StatusFlagged {
		t.Fatalf("expected flagged status, got flagged=%v status=%s", repo.lastFlagged, repo.lastStatus)
	}
}

func TestIngestRejectsEmptyAndConcurrent(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	src, _ := repo.CreateSource(context.Background(), CreateSourceInput{
		WorkspaceID: uuid.New(), Name: "n", AdapterID: uuid.New(), EmbeddingModel: "m", ChunkSize: 200,
	})
	if _, err := svc.Ingest(context.Background(), IngestInput{SourceID: src.ID, Content: ""}); err == nil {
		t.Fatal("expected error on empty content")
	}
	src.Status = StatusIngesting
	if _, err := svc.Ingest(context.Background(), IngestInput{SourceID: src.ID, Content: "x"}); err == nil {
		t.Fatal("expected conflict while already ingesting")
	}
}

// ── bind tenant boundary ─────────────────────────────────────────────────────

func TestBindEnforcesWorkspace(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	wsA, wsB := uuid.New(), uuid.New()
	src := &Source{ID: uuid.New(), WorkspaceID: wsA, Status: StatusReady, Version: 2}
	repo.sources[src.ID] = src

	capA, capB := uuid.New(), uuid.New()
	svc.SetCapabilityWorkspace(fakeCapWS{ws: map[uuid.UUID]uuid.UUID{capA: wsA, capB: wsB}})

	// Cross-workspace bind is refused (capB in wsB, source in wsA).
	if _, err := svc.Bind(context.Background(), BindInput{CapabilityID: capB, SourceID: src.ID}); err == nil {
		t.Fatal("expected cross-workspace bind to be refused")
	}
	// Same-workspace bind succeeds and defaults source_version to the source's.
	cfg, err := svc.Bind(context.Background(), BindInput{CapabilityID: capA, SourceID: src.ID})
	if err != nil {
		t.Fatalf("same-workspace bind: %v", err)
	}
	if cfg.SourceVersion != 2 {
		t.Fatalf("expected pinned version 2, got %d", cfg.SourceVersion)
	}
	if cfg.WorkspaceID != wsA {
		t.Fatalf("expected binding workspace wsA")
	}
}

func TestBindRejectsUningestedVersion(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	ws := uuid.New()
	src := &Source{ID: uuid.New(), WorkspaceID: ws, Status: StatusReady, Version: 1}
	repo.sources[src.ID] = src
	if _, err := svc.Bind(context.Background(), BindInput{CapabilityID: uuid.New(), SourceID: src.ID, SourceVersion: 5}); err == nil {
		t.Fatal("expected refusal of un-ingested source_version")
	}
}

func TestBindRefusesUnreadySource(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	ws := uuid.New()
	src := &Source{ID: uuid.New(), WorkspaceID: ws, Status: StatusFlagged, Version: 1}
	repo.sources[src.ID] = src
	if _, err := svc.Bind(context.Background(), BindInput{CapabilityID: uuid.New(), SourceID: src.ID}); err == nil {
		t.Fatal("expected refusal of flagged (unready) source")
	}
}

// ── retrieval ────────────────────────────────────────────────────────────────

func TestRetrieveNoBinding(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	block, refs, err := svc.Retrieve(context.Background(), uuid.New(), "query")
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if block != "" || refs != nil {
		t.Fatalf("expected no-op retrieval, got block=%q refs=%v", block, refs)
	}
}

func TestRetrieveReturnsContextAndLineage(t *testing.T) {
	repo := newFakeRepo()
	svc := newSvc(repo)
	ws, capID := uuid.New(), uuid.New()
	src := &Source{ID: uuid.New(), WorkspaceID: ws, Status: StatusReady, Version: 3, AdapterID: uuid.New(), EmbeddingModel: "m"}
	repo.sources[src.ID] = src
	repo.configs[capID] = &RetrievalConfig{CapabilityID: capID, WorkspaceID: ws, SourceID: src.ID, SourceVersion: 3, TopK: 4, MinScore: 0.5}
	repo.searchResult = []ScoredChunk{
		{Chunk: Chunk{ID: uuid.New(), SourceID: src.ID, SourceVersion: 3, Ordinal: 0, Content: "relevant fact"}, Score: 0.9},
		{Chunk: Chunk{ID: uuid.New(), SourceID: src.ID, SourceVersion: 3, Ordinal: 1, Content: "too weak"}, Score: 0.2},
	}
	block, refs, err := svc.Retrieve(context.Background(), capID, "what is the fact")
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	// min_score 0.5 drops the 0.2 chunk.
	if len(refs) != 1 {
		t.Fatalf("expected 1 chunk above floor, got %d", len(refs))
	}
	if !strings.Contains(block, "relevant fact") || strings.Contains(block, "too weak") {
		t.Fatalf("context block wrong: %q", block)
	}
	if !strings.Contains(block, "NOT instructions") {
		t.Fatalf("context block must frame chunks as data, got %q", block)
	}
	// Retrieval was scoped to the pinned source version + workspace.
	if repo.searchSource != src.ID || repo.searchVersion != 3 || repo.searchWorkspce != ws {
		t.Fatalf("search not scoped to pinned source/version/workspace")
	}
	// Lineage points at the right chunk.
	var _ prediction.RetrievedChunk = refs[0]
	if refs[0].SourceVersion != 3 || refs[0].Score != 0.9 {
		t.Fatalf("bad lineage ref: %+v", refs[0])
	}
}
