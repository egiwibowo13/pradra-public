package knowledge

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
)

// These exercise the SQL that the in-memory fakes cannot: the full-text
// (lexical) pass, the neighbour range read, and the page_number/file columns
// added in migration 0052. They skip without a database, like every other
// repository test in the codebase.

func testDSN() string {
	if v := os.Getenv("AIFORGE_DB_DSN"); v != "" {
		return v
	}
	return os.Getenv("TEST_DB_DSN")
}

func skipIfNoDB(t *testing.T) (*db.Pool, context.Context) {
	t.Helper()
	d := testDSN()
	if d == "" {
		t.Skip("AIFORGE_DB_DSN not set; skipping knowledge repository integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, ctx
}

// seedWorkspace creates org → workspace and returns (orgID, workspaceID).
func seedWorkspace(t *testing.T, pool *db.Pool, ctx context.Context) (uuid.UUID, uuid.UUID) {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID, wsID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"kn-"+suffix, "kn-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "kn-ws", "kn-ws-"+suffix).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	return orgID, wsID
}

// seedSource creates a source with one ingested version of the given chunks.
// The embedding is a fixed 3-dim vector per chunk so KNN is deterministic.
func seedSource(t *testing.T, r Repository, ctx context.Context, orgID, wsID uuid.UUID, texts []string) *Source {
	t.Helper()
	src, err := r.CreateSource(ctx, CreateSourceInput{
		OrgID: orgID, WorkspaceID: wsID, Name: "manual-" + uuid.NewString()[:8],
		AdapterID: uuid.New(), EmbeddingModel: "test-embed", ChunkSize: 1000, ChunkOverlap: 100,
	})
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	items := make([]chunkItem, 0, len(texts))
	for i, text := range texts {
		items = append(items, chunkItem{
			Ordinal: i, Content: text, TokenCount: len(text) / 4,
			PageNumber: i + 1,
			Embedding:  []float64{float64(i), 1, 0},
		})
	}
	if err := r.ReplaceVersion(ctx, src.ID, 1, items, nil, false, StatusReady, len(texts)); err != nil {
		t.Fatalf("replace version: %v", err)
	}
	got, err := r.GetSource(ctx, src.ID)
	if err != nil {
		t.Fatalf("get source: %v", err)
	}
	return got
}

func TestRepositoryLexicalPassFindsAnExactRareToken(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID, wsID := seedWorkspace(t, pool, ctx)
	src := seedSource(t, r, ctx, orgID, wsID, []string{
		"General guidance on isolating hydraulic components before service.",
		"Valve P1042 must be closed before the pump is restarted.",
		"Log the reading in the maintenance book.",
	})

	rows, err := r.SearchLexical(ctx, src.ID, 1, wsID, []string{"p1042"}, 10)
	if err != nil {
		t.Fatalf("lexical search: %v", err)
	}
	if len(rows) != 1 || rows[0].Ordinal != 1 {
		t.Fatalf("expected exactly the chunk carrying the part number, got %+v", rows)
	}
	// The page number added in 0052 survives the round trip.
	if rows[0].PageNumber != 2 {
		t.Fatalf("page number lost: %d", rows[0].PageNumber)
	}
	// A term nobody wrote matches nothing — the pass must not fall back to
	// returning the whole document.
	none, err := r.SearchLexical(ctx, src.ID, 1, wsID, []string{"zzzznotpresent"}, 10)
	if err != nil {
		t.Fatalf("lexical search: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected no lexical matches, got %d", len(none))
	}
}

func TestRepositoryNeighboursStayInsideTheTenantTriple(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID, wsID := seedWorkspace(t, pool, ctx)
	src := seedSource(t, r, ctx, orgID, wsID, []string{"one", "two", "three", "four", "five"})

	// A second source in a DIFFERENT workspace with overlapping ordinals: the
	// range read must not see any of it.
	otherOrg, otherWS := seedWorkspace(t, pool, ctx)
	seedSource(t, r, ctx, otherOrg, otherWS, []string{"THEIRS-0", "THEIRS-1", "THEIRS-2"})

	rows, err := r.Neighbours(ctx, src.ID, 1, wsID, 1, 3)
	if err != nil {
		t.Fatalf("neighbours: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected ordinals 1..3, got %d rows", len(rows))
	}
	for i, c := range rows {
		if c.Ordinal != i+1 {
			t.Fatalf("neighbours must come back in ordinal order, got %d at %d", c.Ordinal, i)
		}
		if c.WorkspaceID != wsID {
			t.Fatalf("neighbour escaped the workspace: %s", c.WorkspaceID)
		}
	}
	// Wrong workspace, right source: nothing.
	cross, err := r.Neighbours(ctx, src.ID, 1, otherWS, 0, 10)
	if err != nil {
		t.Fatalf("neighbours: %v", err)
	}
	if len(cross) != 0 {
		t.Fatalf("a cross-workspace read returned %d rows", len(cross))
	}
	// Right workspace, a version that was never ingested: nothing.
	oldVersion, err := r.Neighbours(ctx, src.ID, 99, wsID, 0, 10)
	if err != nil {
		t.Fatalf("neighbours: %v", err)
	}
	if len(oldVersion) != 0 {
		t.Fatalf("an unknown version returned %d rows", len(oldVersion))
	}
}

func TestRepositoryFileMetadataRoundTrips(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID, wsID := seedWorkspace(t, pool, ctx)
	src := seedSource(t, r, ctx, orgID, wsID, []string{"page one text", "page two text"})

	f := fileMeta{
		StorageKey: "knowledge/" + wsID.String() + "/" + src.ID.String() + "/x.pdf",
		Filename:   "pump-sop.pdf",
		MIME:       "application/pdf",
		Bytes:      123456,
	}
	if err := r.SetFile(ctx, src.ID, f); err != nil {
		t.Fatalf("set file: %v", err)
	}
	got, err := r.GetSource(ctx, src.ID)
	if err != nil {
		t.Fatalf("get source: %v", err)
	}
	if got.StorageKey != f.StorageKey || got.OriginalFilename != f.Filename ||
		got.MIME != f.MIME || got.Bytes != f.Bytes {
		t.Fatalf("file metadata did not round trip: %+v", got)
	}
	if got.PageCount != 2 {
		t.Fatalf("page_count = %d, want 2", got.PageCount)
	}
}

func TestRepositoryAcknowledgeOnlyClearsAPIIFlag(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID, wsID := seedWorkspace(t, pool, ctx)
	src := seedSource(t, r, ctx, orgID, wsID, []string{"content"})

	// Flagged for a reason that is NOT PII (an unreadable PDF): acknowledging it
	// would mark a source of garbage as fit to serve.
	if err := r.SetStatus(ctx, src.ID, StatusFlagged, "PDF has no usable text layer"); err != nil {
		t.Fatalf("set status: %v", err)
	}
	if _, err := r.Acknowledge(ctx, src.ID, nil); err == nil {
		t.Fatal("expected a non-PII flag to refuse acknowledgement")
	}

	// Flagged for PII: acknowledgeable.
	if err := r.ReplaceVersion(ctx, src.ID, 2,
		[]chunkItem{{Ordinal: 0, Content: "email a@b.com", Embedding: []float64{1, 0, 0}}},
		[]PIIFinding{{Kind: "email", Count: 1}}, true, StatusFlagged, 0); err != nil {
		t.Fatalf("replace version: %v", err)
	}
	got, err := r.Acknowledge(ctx, src.ID, nil)
	if err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if got.Status != StatusReady {
		t.Fatalf("status = %s, want ready", got.Status)
	}
}
