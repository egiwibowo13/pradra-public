package plugin

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping plugin repository integration test")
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

func seedOrg(t *testing.T, pool *db.Pool, ctx context.Context) uuid.UUID {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"plg-"+suffix, "plg-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	return orgID
}

func seedWorkspace(t *testing.T, pool *db.Pool, ctx context.Context, orgID uuid.UUID) uuid.UUID {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var wsID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "ws-"+suffix, "ws-"+suffix).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	return wsID
}

// TestRepositoryRoundTrip proves the schema (migration 0039), the digest FK/
// unique constraints, and the usable-resolution query against real Postgres:
// a granted workspace resolves an enabled version; an ungranted one in the same
// org does not; certification opens the plugin cross-tenant.
func TestRepositoryRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	org := seedOrg(t, pool, ctx)
	wsGranted := seedWorkspace(t, pool, ctx, org)
	wsUngranted := seedWorkspace(t, pool, ctx, org)

	p, err := r.CreatePlugin(ctx, RegisterInput{OrgID: org, Type: TypeAlgorithm, Name: "xgb-" + uuid.NewString()[:6]})
	if err != nil {
		t.Fatalf("create plugin: %v", err)
	}
	num, err := r.NextVersionNumber(ctx, p.ID)
	if err != nil || num != 1 {
		t.Fatalf("next version number = %d, err %v", num, err)
	}
	digest := "sha256:" + hex64
	v, err := r.AddVersion(ctx, AddVersionInput{
		PluginID: p.ID, ImageRef: "r/x@" + digest, ImageDigest: digest,
		InterfaceVersion: "algorithm/v1",
		Manifest:         Manifest{Type: TypeAlgorithm, InterfaceVersion: "algorithm/v1", Entrypoint: []string{"/run"}},
	}, num)
	if err != nil {
		t.Fatalf("add version: %v", err)
	}

	// Re-adding the same digest must violate the unique index (idempotency is
	// enforced above it in the service; here we prove the constraint exists).
	if _, err := r.AddVersion(ctx, AddVersionInput{
		PluginID: p.ID, ImageRef: "r/x@" + digest, ImageDigest: digest,
		InterfaceVersion: "algorithm/v1", Manifest: Manifest{Entrypoint: []string{"/run"}},
	}, 2); err == nil {
		t.Fatal("duplicate digest should violate idx_plugin_versions_plugin_digest")
	}

	// Not usable until enabled.
	if _, _, err := r.ResolveUsableVersion(ctx, wsGranted, TypeAlgorithm, p.Name, 0); err == nil {
		t.Fatal("a submitted version must not resolve as usable")
	}
	if _, err := r.UpdateVersionStatus(ctx, v.ID, StatusValidated, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.UpdateVersionStatus(ctx, v.ID, StatusEnabled, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.UpdatePluginStatus(ctx, p.ID, StatusEnabled, nil); err != nil {
		t.Fatal(err)
	}

	// Still not usable — no grant.
	if _, _, err := r.ResolveUsableVersion(ctx, wsGranted, TypeAlgorithm, p.Name, 0); err == nil {
		t.Fatal("an enabled but ungranted plugin must not resolve")
	}
	if _, err := r.CreateGrant(ctx, p.ID, wsGranted, nil); err != nil {
		t.Fatalf("grant: %v", err)
	}
	// Granted workspace resolves.
	if _, gv, err := r.ResolveUsableVersion(ctx, wsGranted, TypeAlgorithm, p.Name, 0); err != nil || gv.ID != v.ID {
		t.Fatalf("granted workspace must resolve the enabled version: %v", err)
	}
	// Sibling workspace (same org, no grant) does not — the acceptance-criteria
	// isolation boundary.
	if _, _, err := r.ResolveUsableVersion(ctx, wsUngranted, TypeAlgorithm, p.Name, 0); err == nil {
		t.Fatal("a workspace without a grant must not resolve the plugin")
	}

	// Certify → the ungranted workspace (and any org's) now resolves.
	if _, err := r.SetCertified(ctx, p.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.ResolveUsableVersion(ctx, wsUngranted, TypeAlgorithm, p.Name, 0); err != nil {
		t.Fatalf("a certified plugin must resolve cross-workspace: %v", err)
	}

	// ListUsableByType returns the certified plugin for the ungranted workspace.
	usable, err := r.ListUsableByType(ctx, wsUngranted, TypeAlgorithm)
	if err != nil || len(usable) == 0 {
		t.Fatalf("ListUsableByType must include the certified plugin: %v (%d)", err, len(usable))
	}
}
