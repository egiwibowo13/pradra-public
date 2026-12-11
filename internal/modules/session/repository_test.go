package session

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// These tests run against a real Postgres so the SQL itself is proven, not just
// the Go around it: the seq allocation under FOR UPDATE, the jsonb round-trip of
// the D6 principal, the watermark subselect, and the LIMIT-ed retention
// statements. They skip automatically without a DSN (§6.5).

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
		t.Skip("AIFORGE_DB_DSN not set; skipping session repository integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, ctx
}

// seedCapability creates org → workspace → solution → generative capability.
func seedCapability(t *testing.T, pool *db.Pool, ctx context.Context) (orgID, wsID, capID uuid.UUID) {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var solID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"sess-"+suffix, "sess-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "sess-ws", "sess-ws-"+suffix).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_solutions (workspace_id, name) VALUES ($1, $2) RETURNING id`,
		wsID, "sess-sol-"+suffix).Scan(&solID); err != nil {
		t.Fatalf("insert solution: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_capabilities (solution_id, name, type) VALUES ($1, $2, 'text_generation') RETURNING id`,
		solID, "sess-cap-"+suffix).Scan(&capID); err != nil {
		t.Fatalf("insert capability: %v", err)
	}
	return orgID, wsID, capID
}

func newSession(t *testing.T, repo Repository, ctx context.Context, orgID, wsID, capID uuid.UUID, principal map[string]any) *Session {
	t.Helper()
	s, err := repo.Create(ctx, &Session{
		CapabilityID: capID, OrgID: orgID, WorkspaceID: wsID,
		ExternalRef: "shopper-42", Principal: principal,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return s
}

func TestRepositoryPrincipalRoundTrips(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, capID := seedCapability(t, pool, ctx)

	principal := map[string]any{"tenant_id": "store-a", "user_id": "u_991"}
	s := newSession(t, repo, ctx, orgID, wsID, capID, principal)
	got, err := repo.Get(ctx, s.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Principal["tenant_id"] != "store-a" || got.Principal["user_id"] != "u_991" {
		t.Fatalf("principal did not survive the jsonb round trip: %+v", got.Principal)
	}
	if got.ExternalRef != "shopper-42" {
		t.Fatalf("external_ref = %q", got.ExternalRef)
	}

	// A session with no principal must store SQL NULL, keeping "no caller
	// identity" distinct from "an empty one".
	bare := newSession(t, repo, ctx, orgID, wsID, capID, nil)
	var isNull bool
	if err := pool.QueryRow(ctx,
		`SELECT principal IS NULL FROM sessions WHERE id = $1`, bare.ID).Scan(&isNull); err != nil {
		t.Fatalf("null check: %v", err)
	}
	if !isNull {
		t.Fatal("a session with no principal stored a non-NULL value")
	}
}

func TestRepositoryUpdateCannotTouchThePrincipal(t *testing.T) {
	// The immutability guarantee at the SQL layer: Update's statement names only
	// title and status, so there is no path through it that rewrites principal.
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, capID := seedCapability(t, pool, ctx)
	s := newSession(t, repo, ctx, orgID, wsID, capID, map[string]any{"tenant_id": "store-a"})

	title, status := "renamed", StatusArchived
	updated, err := repo.Update(ctx, s.ID, &title, &status)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "renamed" || updated.Status != StatusArchived {
		t.Fatalf("mutable fields did not change: %+v", updated)
	}
	if updated.Principal["tenant_id"] != "store-a" {
		t.Fatalf("principal changed: %+v", updated.Principal)
	}
}

func TestRepositoryAppendTurnAllocatesContiguousSeq(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, capID := seedCapability(t, pool, ctx)
	s := newSession(t, repo, ctx, orgID, wsID, capID, nil)

	for i := 0; i < 3; i++ {
		msgs, err := repo.AppendTurn(ctx, TurnInput{
			SessionID: s.ID, UserContent: "q", AssistantContent: "a",
			ToolDigest:  map[string]any{"lookup": map[string]any{"n": i}},
			InputTokens: 10, OutputTokens: 5, CostUSD: 0.01,
		})
		if err != nil {
			t.Fatalf("AppendTurn %d: %v", i, err)
		}
		if len(msgs) != 2 {
			t.Fatalf("turn %d wrote %d messages, want 2", i, len(msgs))
		}
		if msgs[0].Role != RoleUser || msgs[1].Role != RoleAssistant {
			t.Fatalf("turn %d wrote roles %s/%s", i, msgs[0].Role, msgs[1].Role)
		}
		if msgs[1].Seq != msgs[0].Seq+1 {
			t.Fatalf("turn %d is not contiguous: %d then %d", i, msgs[0].Seq, msgs[1].Seq)
		}
		// The whole turn's spend is booked on the assistant message so a transcript
		// sums to the served cost.
		if msgs[0].CostUSD != 0 || msgs[1].CostUSD != 0.01 {
			t.Fatalf("turn %d spend on the wrong half: %v / %v", i, msgs[0].CostUSD, msgs[1].CostUSD)
		}
		if msgs[1].ToolDigest == nil {
			t.Fatalf("turn %d lost its digest through jsonb", i)
		}
	}

	all, total, err := repo.ListMessages(ctx, MessageListParams{SessionID: s.ID})
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if total != 6 || len(all) != 6 {
		t.Fatalf("want 6 messages, got %d (total %d)", len(all), total)
	}
	for i, m := range all {
		if m.Seq != i+1 {
			t.Fatalf("message %d has seq %d; replay order must be exact", i, m.Seq)
		}
	}

	// The first user message became the title.
	got, err := repo.Get(ctx, s.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Title != "q" || got.MessageCount != 6 || got.LastMessageAt == nil {
		t.Fatalf("session counters not advanced: %+v", got)
	}
}

func TestRepositoryConcurrentTurnsDoNotCollideOnSeq(t *testing.T) {
	// The FOR UPDATE lock is what makes this pass. Without it two concurrent turns
	// pick the same seq and one insert violates UNIQUE (session_id, seq).
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, capID := seedCapability(t, pool, ctx)
	s := newSession(t, repo, ctx, orgID, wsID, capID, nil)

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = repo.AppendTurn(ctx, TurnInput{
				SessionID: s.ID, UserContent: "q", AssistantContent: "a",
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent turn %d failed: %v", i, err)
		}
	}
	_, total, err := repo.ListMessages(ctx, MessageListParams{SessionID: s.ID, PageSize: 200})
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if total != 2*n {
		t.Fatalf("want %d messages after %d concurrent turns, got %d", 2*n, n, total)
	}
}

func TestRepositoryMessagesAfterSummaryHonoursTheWatermark(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, capID := seedCapability(t, pool, ctx)
	s := newSession(t, repo, ctx, orgID, wsID, capID, nil)

	var fourth *Message
	for i := 0; i < 4; i++ {
		msgs, err := repo.AppendTurn(ctx, TurnInput{SessionID: s.ID, UserContent: "q", AssistantContent: "a"})
		if err != nil {
			t.Fatalf("AppendTurn: %v", err)
		}
		if i == 1 {
			fourth = msgs[1] // seq 4
		}
	}
	if err := repo.SetSummary(ctx, s.ID, "the first two turns", fourth.ID); err != nil {
		t.Fatalf("SetSummary: %v", err)
	}
	rest, err := repo.MessagesAfterSummary(ctx, s.ID, 100)
	if err != nil {
		t.Fatalf("MessagesAfterSummary: %v", err)
	}
	if len(rest) != 4 {
		t.Fatalf("want the 4 messages after seq 4, got %d", len(rest))
	}
	if rest[0].Seq != 5 {
		t.Fatalf("first post-watermark message has seq %d, want 5", rest[0].Seq)
	}

	// A watermark whose message was purged degrades to "replay what is left",
	// never to a wrong order or an error.
	if err := repo.SetSummary(ctx, s.ID, "stale", uuid.New()); err != nil {
		t.Fatalf("SetSummary with a dangling watermark: %v", err)
	}
	rest, err = repo.MessagesAfterSummary(ctx, s.ID, 100)
	if err != nil {
		t.Fatalf("MessagesAfterSummary with a dangling watermark: %v", err)
	}
	if len(rest) != 8 || rest[0].Seq != 1 {
		t.Fatalf("a dangling watermark should replay everything left, got %d from seq %d", len(rest), rest[0].Seq)
	}

	// The cap keeps the NEWEST messages: the current question depends on them.
	rest, err = repo.MessagesAfterSummary(ctx, s.ID, 3)
	if err != nil {
		t.Fatalf("MessagesAfterSummary capped: %v", err)
	}
	if len(rest) != 3 || rest[2].Seq != 8 {
		t.Fatalf("cap dropped the wrong end: got %d messages ending at seq %d", len(rest), rest[len(rest)-1].Seq)
	}
}

func TestRepositoryRetentionStatementsAreBounded(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, capID := seedCapability(t, pool, ctx)
	s := newSession(t, repo, ctx, orgID, wsID, capID, nil)

	for i := 0; i < 3; i++ {
		if _, err := repo.AppendTurn(ctx, TurnInput{
			SessionID: s.ID, UserContent: "q", AssistantContent: "a",
			ToolDigest: map[string]any{"lookup": map[string]any{"n": i}},
		}); err != nil {
			t.Fatalf("AppendTurn: %v", err)
		}
	}
	future := time.Now().Add(time.Hour)

	// The digest sweep is deliberately global (it is a retention window, not a
	// per-session operation), so count what is actually there rather than assuming
	// this session's three rows are the only ones in the database.
	var pending int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM session_messages WHERE tool_digest IS NOT NULL`).Scan(&pending); err != nil {
		t.Fatalf("count digests: %v", err)
	}
	if pending < 3 {
		t.Fatalf("expected at least this session's 3 digests, found %d", pending)
	}
	// Each pass is bounded by its LIMIT — that bound is the whole point, since an
	// unbounded UPDATE here would lock the table the serving path reads.
	const batch = 2
	passes, cleared := 0, int64(0)
	for {
		n, err := repo.ClearDigestsOlderThan(ctx, future, batch)
		if err != nil {
			t.Fatalf("ClearDigestsOlderThan: %v", err)
		}
		if n > batch {
			t.Fatalf("a pass cleared %d rows, exceeding its batch limit of %d", n, batch)
		}
		cleared += n
		passes++
		if int(n) < batch {
			break
		}
		if passes > pending+2 {
			t.Fatal("the sweep is not making progress")
		}
	}
	if int(cleared) != pending {
		t.Fatalf("cleared %d of %d digests", cleared, pending)
	}
	if passes < 2 {
		t.Fatalf("the backlog drained in %d pass; the batching was not exercised", passes)
	}
	var leftDigests int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM session_messages WHERE tool_digest IS NOT NULL`).Scan(&leftDigests); err != nil {
		t.Fatalf("recount digests: %v", err)
	}
	if leftDigests != 0 {
		t.Fatalf("%d digests survived the sweep", leftDigests)
	}
	// The transcript itself survives the digest sweep — only the bulk goes.
	_, total, err := repo.ListMessages(ctx, MessageListParams{SessionID: s.ID})
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if total != 6 {
		t.Fatalf("the digest sweep deleted messages: %d left", total)
	}

	// Idle → soft delete → purge. Also global, so assert on this session's row.
	if n, err := repo.SoftDeleteIdleBefore(ctx, future, 100); err != nil || n < 1 {
		t.Fatalf("SoftDeleteIdleBefore: n=%d err=%v", n, err)
	}
	if _, err := repo.Get(ctx, s.ID); domerr.As(err) == nil || domerr.As(err).Code != domerr.CodeNotFound {
		t.Fatalf("a soft-deleted session should read as not-found, got %v", err)
	}
	if n, err := repo.PurgeDeletedBefore(ctx, future, 100); err != nil || n < 1 {
		t.Fatalf("PurgeDeletedBefore: n=%d err=%v", n, err)
	}
	var left int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM session_messages WHERE session_id = $1`, s.ID).Scan(&left); err != nil {
		t.Fatalf("cascade check: %v", err)
	}
	if left != 0 {
		t.Fatalf("purging the session left %d orphan messages", left)
	}
}

func TestRepositoryAgentRunKeepsItsTraceWhenTheSessionIsPurged(t *testing.T) {
	// Deleting a conversation must never delete the audit record of what an agent
	// actually did — hence ON DELETE SET NULL rather than CASCADE on agent_runs.
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, _ := seedCapability(t, pool, ctx)

	// The run needs an agent-typed capability of its own.
	suffix := uuid.NewString()[:8]
	var solID, agentCapID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_solutions (workspace_id, name) VALUES ($1, $2) RETURNING id`,
		wsID, "sess-agent-sol-"+suffix).Scan(&solID); err != nil {
		t.Fatalf("insert solution: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_capabilities (solution_id, name, type) VALUES ($1, $2, 'agent') RETURNING id`,
		solID, "sess-agent-cap-"+suffix).Scan(&agentCapID); err != nil {
		t.Fatalf("insert agent capability: %v", err)
	}
	s := newSession(t, repo, ctx, orgID, wsID, agentCapID, nil)

	var runID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO agent_runs (org_id, workspace_id, capability_id, status, session_id)
VALUES ($1, $2, $3, 'succeeded', $4) RETURNING id`,
		orgID, wsID, agentCapID, s.ID).Scan(&runID); err != nil {
		t.Fatalf("insert agent run: %v", err)
	}

	if err := repo.SoftDelete(ctx, s.ID); err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	if _, err := repo.PurgeDeletedBefore(ctx, time.Now().Add(time.Hour), 10); err != nil {
		t.Fatalf("PurgeDeletedBefore: %v", err)
	}

	var status string
	var sessionRef *uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT status, session_id FROM agent_runs WHERE id = $1`, runID).Scan(&status, &sessionRef); err != nil {
		t.Fatalf("the run was deleted with its session: %v", err)
	}
	if status != "succeeded" {
		t.Fatalf("run status changed to %q", status)
	}
	if sessionRef != nil {
		t.Fatalf("session_id should be NULL after the purge, got %v", *sessionRef)
	}
}
