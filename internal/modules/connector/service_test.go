package connector

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/secret"
)

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeRepo struct {
	mu         sync.Mutex
	connectors map[uuid.UUID]*Connector
	secrets    map[uuid.UUID][]byte
	syncs      map[uuid.UUID]*Sync
	setTarget  []uuid.UUID // connector ids that had a target set
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		connectors: map[uuid.UUID]*Connector{},
		secrets:    map[uuid.UUID][]byte{},
		syncs:      map[uuid.UUID]*Sync{},
	}
}

func (r *fakeRepo) Create(_ context.Context, in UpsertInput, sealed []byte) (*Connector, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := &Connector{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, Name: in.Name, Type: in.Type,
		Config: in.Config, SchemaMapping: in.SchemaMapping, DatasetName: in.DatasetName,
		Enabled: in.Enabled, ScheduleIntervalSeconds: in.ScheduleIntervalSeconds,
		HasSecret: len(sealed) > 0 || in.SecretID != nil, SecretID: in.SecretID, Status: StatusActive,
	}
	r.connectors[c.ID] = c
	if len(sealed) > 0 {
		r.secrets[c.ID] = sealed
	}
	return c, nil
}

func (r *fakeRepo) Update(_ context.Context, id uuid.UUID, in UpsertInput, sealed []byte, replace bool, _ *uuid.UUID) (*Connector, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.connectors[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "connector not found")
	}
	c.Name, c.Config, c.SchemaMapping = in.Name, in.Config, in.SchemaMapping
	if in.SecretID != nil {
		c.SecretID = in.SecretID
	}
	if replace {
		if len(sealed) > 0 {
			r.secrets[id] = sealed
		} else {
			delete(r.secrets, id)
		}
	}
	c.HasSecret = len(r.secrets[id]) > 0 || c.SecretID != nil
	return c, nil
}

func (r *fakeRepo) GetByID(_ context.Context, id uuid.UUID) (*Connector, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.connectors[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "connector not found")
	}
	cp := *c
	return &cp, nil
}

func (r *fakeRepo) List(_ context.Context, p ListParams) ([]*Connector, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*Connector
	for _, c := range r.connectors {
		if c.WorkspaceID == p.WorkspaceID {
			cp := *c
			out = append(out, &cp)
		}
	}
	return out, len(out), nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.connectors, id)
	return nil
}

func (r *fakeRepo) GetSecret(_ context.Context, id uuid.UUID) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.secrets[id], nil
}

func (r *fakeRepo) CountBySecretID(_ context.Context, secretID uuid.UUID) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.connectors {
		if c.SecretID != nil && *c.SecretID == secretID {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) SetTargetDataset(_ context.Context, id, datasetID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.connectors[id]; ok {
		c.TargetDatasetID = &datasetID
	}
	r.setTarget = append(r.setTarget, id)
	return nil
}

func (r *fakeRepo) TouchSync(_ context.Context, id uuid.UUID, at time.Time, status SyncStatus, next *time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.connectors[id]; ok {
		c.LastSyncAt = &at
		c.LastSyncStatus = string(status)
		c.NextSyncAt = next
	}
	return nil
}

func (r *fakeRepo) ListDue(_ context.Context, now time.Time) ([]*Connector, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*Connector
	for _, c := range r.connectors {
		if c.Enabled && c.NextSyncAt != nil && !c.NextSyncAt.After(now) {
			cp := *c
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (r *fakeRepo) CreateSync(_ context.Context, s *Sync) (*Sync, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s.ID = uuid.New()
	if s.Status == "" {
		s.Status = SyncPending
	}
	cp := *s
	r.syncs[s.ID] = &cp
	return s, nil
}

func (r *fakeRepo) GetSync(_ context.Context, id uuid.UUID) (*Sync, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.syncs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "sync not found")
	}
	cp := *s
	return &cp, nil
}

func (r *fakeRepo) UpdateSync(_ context.Context, s *Sync) (*Sync, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *s
	r.syncs[s.ID] = &cp
	return s, nil
}

func (r *fakeRepo) ListSyncs(_ context.Context, p SyncListParams) ([]*Sync, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*Sync
	for _, s := range r.syncs {
		if s.ConnectorID == p.ConnectorID {
			cp := *s
			out = append(out, &cp)
		}
	}
	return out, len(out), nil
}

func (r *fakeRepo) HasActiveSync(_ context.Context, connectorID uuid.UUID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.syncs {
		if s.ConnectorID == connectorID && (s.Status == SyncPending || s.Status == SyncRunning) {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) latestSync(connectorID uuid.UUID) *Sync {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.syncs {
		if s.ConnectorID == connectorID {
			cp := *s
			return &cp
		}
	}
	return nil
}

// fakeAdapter returns a fixed CSV and records the credential it was handed.
type fakeAdapter struct {
	csv     string
	err     error
	gotCred Credential
	gotCfg  SourceConfig
}

func (a *fakeAdapter) Fetch(_ context.Context, _ uuid.UUID, cfg SourceConfig, cred Credential) (io.ReadCloser, error) {
	a.gotCred = cred
	a.gotCfg = cfg
	if a.err != nil {
		return nil, a.err
	}
	return io.NopCloser(strings.NewReader(a.csv)), nil
}

// fakeSink records the ingest requests and the CSV bytes it received.
type fakeSink struct {
	mu       sync.Mutex
	calls    []DatasetIngest
	bodies   []string
	nextDsID uuid.UUID
	version  int
}

func (s *fakeSink) Ingest(_ context.Context, in DatasetIngest, r io.Reader) (DatasetVersionRef, error) {
	b, _ := io.ReadAll(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, in)
	s.bodies = append(s.bodies, string(b))
	dsID := s.nextDsID
	if in.DatasetID != nil {
		dsID = *in.DatasetID
	} else if dsID == (uuid.UUID{}) {
		dsID = uuid.New()
		s.nextDsID = dsID
	}
	s.version++
	return DatasetVersionRef{DatasetID: dsID, VersionID: uuid.New(), VersionNumber: s.version, RowCount: 2}, nil
}

func newTestBox(t *testing.T) *secret.Box {
	t.Helper()
	key := make([]byte, secret.KeySize)
	rand.Read(key)
	b, err := secret.NewBox(key)
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	return b
}

func newTestService(t *testing.T, repo Repository, sink DatasetSink, adapter Adapter) *Service {
	t.Helper()
	s := NewService(repo)
	s.SetSink(sink)
	s.SetCipher(newTestBox(t))
	s.SetAdapter(TypePostgres, adapter)
	s.SetSweepInterval(0) // no background ticker in tests
	return s
}

// ── tests ────────────────────────────────────────────────────────────────────

func TestCreateSealsSecretRoundTrip(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{})
	cred := &Credential{Username: "svc", Password: "hunter2"}
	c, err := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"}, Secret: cred,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !c.HasSecret {
		t.Fatal("HasSecret should be true")
	}
	sealed := repo.secrets[c.ID]
	if len(sealed) == 0 {
		t.Fatal("no sealed secret stored")
	}
	if strings.Contains(string(sealed), "hunter2") {
		t.Fatal("stored secret is not encrypted")
	}
	got, err := svc.openSecret(sealed)
	if err != nil {
		t.Fatalf("openSecret: %v", err)
	}
	if got.Username != "svc" || got.Password != "hunter2" {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestCreateSecretWithoutCipherRefused(t *testing.T) {
	svc := NewService(newFakeRepo())
	svc.SetSink(&fakeSink{})
	svc.SetAdapter(TypePostgres, &fakeAdapter{})
	// No cipher configured.
	_, err := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
		Secret: &Credential{Password: "x"},
	})
	if err == nil {
		t.Fatal("expected refusal when storing a secret without a cipher")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want invalid_input, got %v", err)
	}
}

func TestCreateWithoutSecretNoCipherOK(t *testing.T) {
	svc := NewService(newFakeRepo())
	svc.SetSink(&fakeSink{})
	svc.SetAdapter(TypeS3, &fakeAdapter{})
	_, err := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pub", Type: TypeS3,
		Config: SourceConfig{Bucket: "b", ObjectKey: "k.csv"},
	})
	if err != nil {
		t.Fatalf("a secret-less connector should not need a cipher: %v", err)
	}
}

func TestExecuteHappyPathNewFamily(t *testing.T) {
	repo := newFakeRepo()
	sink := &fakeSink{}
	adapter := &fakeAdapter{csv: "a,b\n1,2\n3,4\n"}
	svc := newTestService(t, repo, sink, adapter)

	c, _ := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
		Secret: &Credential{Username: "u", Password: "p"},
	})
	sync, err := svc.repo.CreateSync(context.Background(), &Sync{ConnectorID: c.ID, WorkspaceID: c.WorkspaceID, Trigger: SyncTriggerManual})
	if err != nil {
		t.Fatalf("CreateSync: %v", err)
	}
	if err := svc.Execute(context.Background(), sync.ID); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if len(sink.calls) != 1 {
		t.Fatalf("want 1 ingest, got %d", len(sink.calls))
	}
	if sink.calls[0].DatasetID != nil {
		t.Fatal("first sync should ingest into a new family (nil DatasetID)")
	}
	// The decrypted credential must reach the adapter.
	if adapter.gotCred.Username != "u" || adapter.gotCred.Password != "p" {
		t.Fatalf("adapter did not receive decrypted credential: %+v", adapter.gotCred)
	}
	// Target dataset adopted after the first sync.
	if len(repo.setTarget) != 1 {
		t.Fatalf("SetTargetDataset should be called once, got %d", len(repo.setTarget))
	}
	got := repo.latestSync(c.ID)
	if got.Status != SyncSucceeded {
		t.Fatalf("sync status = %q, want succeeded", got.Status)
	}
	if got.DatasetVersionID == nil || got.RowCount != 2 {
		t.Fatalf("sync did not record version/rows: %+v", got)
	}
}

func TestExecuteAppendsToExistingFamily(t *testing.T) {
	repo := newFakeRepo()
	sink := &fakeSink{}
	svc := newTestService(t, repo, sink, &fakeAdapter{csv: "a\n1\n2\n"})

	c, _ := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
	})
	existing := uuid.New()
	repo.connectors[c.ID].TargetDatasetID = &existing

	sync, _ := svc.repo.CreateSync(context.Background(), &Sync{ConnectorID: c.ID, WorkspaceID: c.WorkspaceID, Trigger: SyncTriggerManual})
	if err := svc.Execute(context.Background(), sync.ID); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if sink.calls[0].DatasetID == nil || *sink.calls[0].DatasetID != existing {
		t.Fatal("subsequent sync should append to the existing family")
	}
	if len(repo.setTarget) != 0 {
		t.Fatal("SetTargetDataset must not be called when a target already exists")
	}
}

func TestExecuteAppliesSchemaMapping(t *testing.T) {
	repo := newFakeRepo()
	sink := &fakeSink{}
	svc := newTestService(t, repo, sink, &fakeAdapter{csv: "old_a,old_b\n1,2\n"})
	c, _ := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config:        SourceConfig{Host: "h", Database: "d", Table: "t"},
		SchemaMapping: map[string]string{"old_a": "a", "old_b": "b"},
	})
	sync, _ := svc.repo.CreateSync(context.Background(), &Sync{ConnectorID: c.ID, WorkspaceID: c.WorkspaceID, Trigger: SyncTriggerManual})
	if err := svc.Execute(context.Background(), sync.ID); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.HasPrefix(sink.bodies[0], "a,b\n") {
		t.Fatalf("schema mapping not applied to ingested CSV: %q", sink.bodies[0])
	}
}

func TestExecuteFailRecordsError(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{err: errors.New("connection refused")})
	c, _ := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
	})
	sync, _ := svc.repo.CreateSync(context.Background(), &Sync{ConnectorID: c.ID, WorkspaceID: c.WorkspaceID, Trigger: SyncTriggerManual})
	if err := svc.Execute(context.Background(), sync.ID); err == nil {
		t.Fatal("Execute should return the adapter error")
	}
	got := repo.latestSync(c.ID)
	if got.Status != SyncFailed || !strings.Contains(got.Error, "connection refused") {
		t.Fatalf("failed sync not recorded: %+v", got)
	}
}

func TestSyncConflictWhenAlreadyRunning(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{csv: "a\n1\n"})
	c, _ := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
	})
	// Pre-seed an in-flight sync.
	svc.repo.CreateSync(context.Background(), &Sync{ConnectorID: c.ID, WorkspaceID: c.WorkspaceID, Trigger: SyncTriggerManual, Status: SyncRunning})
	_, err := svc.Sync(context.Background(), c.ID, SyncTriggerManual, nil)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestSweepFiresDueConnectors(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{csv: "a\n1\n"})
	c, _ := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
	})
	past := time.Now().Add(-time.Hour)
	repo.connectors[c.ID].Enabled = true
	repo.connectors[c.ID].NextSyncAt = &past

	svc.Sweep(context.Background())
	// Sweep creates one sync row (fired the schedule).
	if got := repo.latestSync(c.ID); got == nil {
		t.Fatal("sweep did not create a sync for the due connector")
	} else if got.Trigger != SyncTriggerSchedule {
		t.Fatalf("expected schedule trigger, got %q", got.Trigger)
	}
}

// ── secret store (P-148) integration ────────────────────────────────────────

type fakeSecretStore struct {
	orgOf   map[uuid.UUID]uuid.UUID
	typeOf  map[uuid.UUID]string
	payload map[uuid.UUID]map[string]string
}

func newFakeSecretStore() *fakeSecretStore {
	return &fakeSecretStore{
		orgOf: map[uuid.UUID]uuid.UUID{}, typeOf: map[uuid.UUID]string{},
		payload: map[uuid.UUID]map[string]string{},
	}
}

func (f *fakeSecretStore) add(id, org uuid.UUID, typ string, payload map[string]string) {
	f.orgOf[id], f.typeOf[id], f.payload[id] = org, typ, payload
}

func (f *fakeSecretStore) Lookup(_ context.Context, id uuid.UUID) (uuid.UUID, string, error) {
	org, ok := f.orgOf[id]
	if !ok {
		return uuid.UUID{}, "", domerr.New(domerr.CodeNotFound, "secret not found")
	}
	return org, f.typeOf[id], nil
}

func (f *fakeSecretStore) Resolve(_ context.Context, id uuid.UUID, expectedType string) (map[string]string, error) {
	typ, ok := f.typeOf[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "secret not found")
	}
	if typ != expectedType {
		return nil, domerr.New(domerr.CodeInvalidInput, "type mismatch")
	}
	return f.payload[id], nil
}

type fakeWorkspaceOrgLookup struct {
	orgOf map[uuid.UUID]uuid.UUID
}

func (f *fakeWorkspaceOrgLookup) OrgOf(_ context.Context, workspaceID uuid.UUID) (uuid.UUID, error) {
	org, ok := f.orgOf[workspaceID]
	if !ok {
		return uuid.UUID{}, domerr.New(domerr.CodeNotFound, "workspace not found")
	}
	return org, nil
}

func TestCreateWithSecretIDResolvesFromStoreAtSync(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{csv: "a,b\n1,2\n"})
	org, ws := uuid.New(), uuid.New()
	secretID := uuid.New()

	store := newFakeSecretStore()
	store.add(secretID, org, secretTypeDBCredential, map[string]string{"username": "svc", "password": "hunter2"})
	svc.SetSecretStore(store)
	svc.SetWorkspaceOrgLookup(&fakeWorkspaceOrgLookup{orgOf: map[uuid.UUID]uuid.UUID{ws: org}})

	c, err := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: ws, Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"}, SecretID: &secretID,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !c.HasSecret || c.SecretID == nil || *c.SecretID != secretID {
		t.Fatalf("connector should reference the secret: %+v", c)
	}

	sync, err := svc.Sync(context.Background(), c.ID, SyncTriggerManual, nil)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	waitForTerminal(t, svc, sync.ID)
}

func TestCreateWithSecretIDCrossOrgRefused(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{})
	otherOrg, ws := uuid.New(), uuid.New()
	secretID := uuid.New()

	store := newFakeSecretStore()
	store.add(secretID, otherOrg, secretTypeDBCredential, map[string]string{"password": "p"})
	svc.SetSecretStore(store)
	svc.SetWorkspaceOrgLookup(&fakeWorkspaceOrgLookup{orgOf: map[uuid.UUID]uuid.UUID{ws: uuid.New()}})

	_, err := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: ws, Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"}, SecretID: &secretID,
	})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("want not-found for cross-org secret reference, got %v", err)
	}
}

func TestCreateWithSecretIDWrongTypeRefused(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{})
	org, ws := uuid.New(), uuid.New()
	secretID := uuid.New()

	store := newFakeSecretStore()
	store.add(secretID, org, secretTypeS3Credential, map[string]string{"access_key": "ak", "secret_key": "sk"})
	svc.SetSecretStore(store)
	svc.SetWorkspaceOrgLookup(&fakeWorkspaceOrgLookup{orgOf: map[uuid.UUID]uuid.UUID{ws: org}})

	_, err := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: ws, Name: "pg", Type: TypePostgres, // SQL type wants db_credential, not s3_credential
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"}, SecretID: &secretID,
	})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for wrong secret type, got %v", err)
	}
}

func TestConnectorCountBySecretDelegatesToRepo(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{})
	org, ws := uuid.New(), uuid.New()
	secretID := uuid.New()

	store := newFakeSecretStore()
	store.add(secretID, org, secretTypeDBCredential, map[string]string{"password": "p"})
	svc.SetSecretStore(store)
	svc.SetWorkspaceOrgLookup(&fakeWorkspaceOrgLookup{orgOf: map[uuid.UUID]uuid.UUID{ws: org}})

	if _, err := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: ws, Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"}, SecretID: &secretID,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	n, err := svc.CountBySecret(context.Background(), secretID)
	if err != nil {
		t.Fatalf("CountBySecret: %v", err)
	}
	if n != 1 {
		t.Fatalf("CountBySecret = %d, want 1", n)
	}
}

// waitForTerminal polls the in-memory repo for a sync to leave pending/running,
// bounding the wait since Sync launches Execute in a goroutine.
func waitForTerminal(t *testing.T, svc *Service, syncID uuid.UUID) *Sync {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s, err := svc.GetSync(context.Background(), syncID)
		if err != nil {
			t.Fatalf("GetSync: %v", err)
		}
		if s.Status == SyncSucceeded || s.Status == SyncFailed {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("sync did not reach a terminal state in time")
	return nil
}
