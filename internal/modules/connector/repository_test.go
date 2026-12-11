package connector

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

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
		t.Skip("AIFORGE_DB_DSN not set; skipping connector repository integration test")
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

func seedWorkspace(t *testing.T, pool *db.Pool, ctx context.Context) uuid.UUID {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID, wsID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"conn-"+suffix, "conn-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "ws-"+suffix, "ws-"+suffix).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	return wsID
}

func TestRepoConnectorCRUD(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	ws := seedWorkspace(t, pool, ctx)

	interval := int64(3600)
	in := UpsertInput{
		WorkspaceID: ws, Name: "sales-pg", Type: TypePostgres,
		Config:                  SourceConfig{Host: "db", Port: 5432, Database: "app", Table: "sales", SSLMode: "disable"},
		SchemaMapping:           map[string]string{"amt": "amount"},
		DatasetName:             "sales",
		Enabled:                 true,
		ScheduleIntervalSeconds: &interval,
	}
	c, err := repo.Create(ctx, in, []byte("sealed-bytes"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !c.HasSecret {
		t.Fatal("HasSecret should be true when ciphertext stored")
	}
	if c.ScheduleIntervalSeconds == nil || *c.ScheduleIntervalSeconds != 3600 {
		t.Fatalf("schedule interval round trip: %+v", c.ScheduleIntervalSeconds)
	}
	if c.NextSyncAt == nil {
		t.Fatal("next_sync_at should be set for an armed schedule")
	}
	if c.Config.Table != "sales" || c.SchemaMapping["amt"] != "amount" {
		t.Fatalf("config/mapping round trip: %+v %+v", c.Config, c.SchemaMapping)
	}

	// GetSecret returns the raw ciphertext, and ordinary reads never do.
	sealed, err := repo.GetSecret(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetSecret: %v", err)
	}
	if string(sealed) != "sealed-bytes" {
		t.Fatalf("GetSecret = %q", sealed)
	}

	// Duplicate name in the same workspace conflicts.
	if _, err := repo.Create(ctx, in, nil); err == nil {
		t.Fatal("duplicate connector name should conflict")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want conflict, got %v", err)
	}

	// Update without replacing the secret keeps it.
	in.Description = "updated"
	if _, err := repo.Update(ctx, c.ID, in, nil, false, nil); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if sealed, _ := repo.GetSecret(ctx, c.ID); string(sealed) != "sealed-bytes" {
		t.Fatal("secret should survive an update that does not replace it")
	}

	list, total, err := repo.List(ctx, ListParams{WorkspaceID: ws})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("List = %d/%d err=%v", len(list), total, err)
	}

	if err := repo.Delete(ctx, c.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.GetByID(ctx, c.ID); domerr.As(err) == nil {
		t.Fatal("deleted connector should be not found")
	}
}

func TestRepoSyncLifecycle(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	ws := seedWorkspace(t, pool, ctx)
	c, err := repo.Create(ctx, UpsertInput{
		WorkspaceID: ws, Name: "s3-import", Type: TypeS3,
		Config: SourceConfig{Bucket: "b", ObjectKey: "k.csv"}, DatasetName: "imp",
	}, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	sync, err := repo.CreateSync(ctx, &Sync{ConnectorID: c.ID, WorkspaceID: ws, Trigger: SyncTriggerManual})
	if err != nil {
		t.Fatalf("CreateSync: %v", err)
	}
	if active, _ := repo.HasActiveSync(ctx, c.ID); !active {
		t.Fatal("a pending sync should count as active")
	}

	sync.Status = SyncFailed
	sync.Error = "boom"
	out, err := repo.UpdateSync(ctx, sync)
	if err != nil {
		t.Fatalf("UpdateSync: %v", err)
	}
	if out.FinishedAt == nil {
		t.Fatal("finished_at should be set on a terminal sync")
	}
	if active, _ := repo.HasActiveSync(ctx, c.ID); active {
		t.Fatal("a failed sync should not count as active")
	}

	syncs, total, err := repo.ListSyncs(ctx, SyncListParams{ConnectorID: c.ID})
	if err != nil || total != 1 || len(syncs) != 1 {
		t.Fatalf("ListSyncs = %d/%d err=%v", len(syncs), total, err)
	}
}
