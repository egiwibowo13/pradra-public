package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

const (
	// syncTimeout bounds one ingest run so a lost source connection cannot leave
	// a sync stuck in `running` forever, wedging the connector's automation.
	syncTimeout = 30 * time.Minute
	// defaultSweepInterval is how often armed schedules are checked.
	defaultSweepInterval = 5 * time.Minute
)

// Service is the connector module's business logic: registry CRUD with secret
// sealing, on-demand and scheduled syncs, and the sweep that fires due
// schedules. It owns no ingestion past the source pull — an adapter yields a
// CSV and the dataset sink freezes it into a version.
type Service struct {
	repo       Repository
	sink       DatasetSink
	cipher     Cipher
	adapters   map[Type]Adapter
	secrets    SecretStore
	workspaces WorkspaceOrgLookup

	sweepInterval time.Duration
	log           *slog.Logger
	// now is swappable in tests so schedule maths needs no real sleeps.
	now func() time.Time
}

// NewService builds a Service. Collaborators are wired with the Set* methods.
func NewService(repo Repository) *Service {
	return &Service{
		repo:          repo,
		adapters:      map[Type]Adapter{},
		sweepInterval: defaultSweepInterval,
		log:           slog.Default(),
		now:           func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetSink(d DatasetSink)                       { s.sink = d }
func (s *Service) SetCipher(c Cipher)                          { s.cipher = c }
func (s *Service) SetAdapter(t Type, a Adapter)                { s.adapters[t] = a }
func (s *Service) SetSecretStore(ss SecretStore)               { s.secrets = ss }
func (s *Service) SetWorkspaceOrgLookup(wl WorkspaceOrgLookup) { s.workspaces = wl }

// UseDefaultAdapters registers the built-in postgres, mysql, and s3 adapters.
func (s *Service) UseDefaultAdapters() {
	s.adapters[TypePostgres] = NewSQLAdapter(TypePostgres)
	s.adapters[TypeMySQL] = NewSQLAdapter(TypeMySQL)
	s.adapters[TypeS3] = NewS3Adapter()
}

// SetSweepInterval sets the scheduler tick; <= 0 disables the scheduler.
func (s *Service) SetSweepInterval(d time.Duration) { s.sweepInterval = d }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ErrUnavailable is returned when the sink is not wired. The HTTP layer maps a
// domain internal error to 500.
var ErrUnavailable = domerr.New(domerr.CodeInternal, "connectors are not configured (object storage required)")

func (s *Service) ready() error {
	if s.repo == nil || s.sink == nil || len(s.adapters) == 0 {
		return ErrUnavailable
	}
	return nil
}

// ── secret sealing ───────────────────────────────────────────────────────────

// sealSecret encrypts a credential blob for storage. A zero credential seals to
// nothing (NULL column). A non-zero credential without a configured cipher is
// refused rather than persisted in the clear.
func (s *Service) sealSecret(cred *Credential) ([]byte, error) {
	if cred == nil || cred.IsZero() {
		return nil, nil
	}
	if s.cipher == nil {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"connector secrets cannot be stored: AIFORGE_CONNECTOR_SECRET_KEY is not configured")
	}
	b, err := json.Marshal(cred)
	if err != nil {
		return nil, fmt.Errorf("connector: encode credential: %w", err)
	}
	return s.cipher.Seal(b)
}

// openSecret decrypts a stored credential blob.
func (s *Service) openSecret(sealed []byte) (Credential, error) {
	if len(sealed) == 0 {
		return Credential{}, nil
	}
	if s.cipher == nil {
		return Credential{}, domerr.New(domerr.CodeInternal,
			"connector secret cannot be read: AIFORGE_CONNECTOR_SECRET_KEY is not configured")
	}
	pt, err := s.cipher.Open(sealed)
	if err != nil {
		return Credential{}, fmt.Errorf("connector: open credential: %w", err)
	}
	var c Credential
	if err := json.Unmarshal(pt, &c); err != nil {
		return Credential{}, fmt.Errorf("connector: decode credential: %w", err)
	}
	return c, nil
}

// resolveCredential returns the decrypted credential for a connector: through
// the central secret store when secret_id is set (the primary path), else the
// connector's own inline secret_ciphertext (the additive fallback).
func (s *Service) resolveCredential(ctx context.Context, c *Connector) (Credential, error) {
	if c.SecretID != nil {
		if s.secrets == nil {
			return Credential{}, domerr.New(domerr.CodeInternal, "secret store is not configured")
		}
		payload, err := s.secrets.Resolve(ctx, *c.SecretID, expectedSecretType(c.Type))
		if err != nil {
			return Credential{}, err
		}
		if c.Type.IsSQL() {
			return Credential{Username: payload["username"], Password: payload["password"]}, nil
		}
		return Credential{AccessKey: payload["access_key"], SecretKey: payload["secret_key"]}, nil
	}
	sealed, err := s.repo.GetSecret(ctx, c.ID)
	if err != nil {
		return Credential{}, err
	}
	return s.openSecret(sealed)
}

// CountBySecret reports how many connectors reference a central secret store
// (P-148) entry — satisfies secretstore.ReferenceCounter structurally.
func (s *Service) CountBySecret(ctx context.Context, secretID uuid.UUID) (int, error) {
	return s.repo.CountBySecretID(ctx, secretID)
}

// ── registry CRUD ────────────────────────────────────────────────────────────

// Create registers a new connector, sealing its secret before persistence.
func (s *Service) Create(ctx context.Context, in UpsertInput) (*Connector, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if err := s.checkSecretRef(ctx, in.WorkspaceID, in.Type, in.SecretID); err != nil {
		return nil, err
	}
	// secret_id is the primary path when set; an inline secret sent alongside
	// it is ignored rather than layered on top.
	var sealed []byte
	if in.SecretID == nil {
		var err error
		if sealed, err = s.sealSecret(in.Secret); err != nil {
			return nil, err
		}
	}
	return s.repo.Create(ctx, in, sealed)
}

// Update replaces a connector's fields. A nil Secret keeps the stored one; a
// non-nil Secret replaces it (a zero credential clears it).
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpsertInput, updatedBy *uuid.UUID) (*Connector, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if err := s.checkSecretRef(ctx, in.WorkspaceID, in.Type, in.SecretID); err != nil {
		return nil, err
	}
	replaceSecret := in.SecretID == nil && in.Secret != nil
	var sealed []byte
	if replaceSecret {
		var err error
		if sealed, err = s.sealSecret(in.Secret); err != nil {
			return nil, err
		}
	}
	return s.repo.Update(ctx, id, in, sealed, replaceSecret, updatedBy)
}

// checkSecretRef validates a secret_id reference at save time: the secret
// must exist, belong to the connector's workspace's org (cross-tenant
// reference is answered not-found, never leaked), and be of the type this
// connector's Type expects (db_credential for SQL, s3_credential for S3). A
// nil id is a no-op — callers still using the inline secret_ciphertext path
// skip this entirely.
func (s *Service) checkSecretRef(ctx context.Context, workspaceID uuid.UUID, t Type, secretID *uuid.UUID) error {
	if secretID == nil {
		return nil
	}
	if s.secrets == nil || s.workspaces == nil {
		return domerr.New(domerr.CodeInvalidInput, "secret store is not configured")
	}
	orgID, err := s.workspaces.OrgOf(ctx, workspaceID)
	if err != nil {
		return err
	}
	secOrg, secType, err := s.secrets.Lookup(ctx, *secretID)
	if err != nil {
		return err
	}
	if secOrg != orgID {
		return domerr.New(domerr.CodeNotFound, "secret not found")
	}
	want := expectedSecretType(t)
	if secType != want {
		return domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("secret must be of type %q, not %q", want, secType))
	}
	return nil
}

// Get returns a connector.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Connector, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of a workspace's connectors.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Connector, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.List(ctx, p)
}

// Delete soft-deletes and disarms a connector.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

// ── syncing ──────────────────────────────────────────────────────────────────

// Sync starts an ingest run and orchestrates the pull in the background so an
// HTTP caller is not held open for the length of a database pull. It returns as
// soon as the sync row is recorded.
func (s *Service) Sync(ctx context.Context, connectorID uuid.UUID, trigger SyncTrigger, createdBy *uuid.UUID) (*Sync, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if !trigger.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid trigger")
	}
	c, err := s.repo.GetByID(ctx, connectorID)
	if err != nil {
		return nil, err
	}
	if _, ok := s.adapters[c.Type]; !ok {
		return nil, domerr.New(domerr.CodeInvalidInput, "no adapter for connector type "+string(c.Type))
	}
	// One sync at a time: two concurrent pulls would race to append versions to
	// the same dataset family.
	if busy, err := s.repo.HasActiveSync(ctx, connectorID); err != nil {
		return nil, err
	} else if busy {
		return nil, domerr.New(domerr.CodeConflict, "a sync is already in progress for this connector")
	}
	sync, err := s.repo.CreateSync(ctx, &Sync{
		ConnectorID: c.ID,
		WorkspaceID: c.WorkspaceID,
		Trigger:     trigger,
		Status:      SyncPending,
		CreatedBy:   createdBy,
	})
	if err != nil {
		return nil, err
	}
	go func(id uuid.UUID) {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), syncTimeout)
		defer cancel()
		if err := s.Execute(bg, id); err != nil {
			s.log.Error("connector: sync failed", "sync_id", id, "err", err)
		}
	}(sync.ID)
	return sync, nil
}

// Execute drives one sync: pull → map columns → ingest into a dataset version.
// Exported so a test (and a future queue worker) can run it synchronously.
func (s *Service) Execute(ctx context.Context, syncID uuid.UUID) error {
	sync, err := s.repo.GetSync(ctx, syncID)
	if err != nil {
		return err
	}
	if sync.Status == SyncSucceeded || sync.Status == SyncFailed {
		return nil
	}
	c, err := s.repo.GetByID(ctx, sync.ConnectorID)
	if err != nil {
		return s.failSync(ctx, sync, nil, err)
	}
	adapter, ok := s.adapters[c.Type]
	if !ok {
		return s.failSync(ctx, sync, c, fmt.Errorf("no adapter for connector type %q", c.Type))
	}
	cred, err := s.resolveCredential(ctx, c)
	if err != nil {
		return s.failSync(ctx, sync, c, err)
	}

	sync.Status = SyncRunning
	if sync, err = s.repo.UpdateSync(ctx, sync); err != nil {
		return err
	}

	reader, err := adapter.Fetch(ctx, c.WorkspaceID, c.Config, cred)
	if err != nil {
		return s.failSync(ctx, sync, c, err)
	}
	// applySchemaMapping either returns the original reader (empty mapping) or a
	// wrapper that closes the original exactly once; on error it has already
	// closed the original, so only defer Close on the success path.
	reader, err = applySchemaMapping(reader, c.SchemaMapping)
	if err != nil {
		return s.failSync(ctx, sync, c, err)
	}
	defer reader.Close()

	ref, err := s.sink.Ingest(ctx, DatasetIngest{
		WorkspaceID: c.WorkspaceID,
		DatasetID:   c.TargetDatasetID,
		Name:        c.DatasetName,
		Description: "Ingested by connector " + c.Name,
		CreatedBy:   sync.CreatedBy,
	}, reader)
	if err != nil {
		return s.failSync(ctx, sync, c, err)
	}

	// First sync of a connector adopts the family it just created, so every
	// later sync appends a version to it instead of starting a new family.
	if c.TargetDatasetID == nil {
		if err := s.repo.SetTargetDataset(ctx, c.ID, ref.DatasetID); err != nil {
			s.log.Warn("connector: set target dataset", "connector_id", c.ID, "err", err)
		}
	}

	sync.Status = SyncSucceeded
	sync.DatasetID = &ref.DatasetID
	sync.DatasetVersionID = &ref.VersionID
	sync.RowCount = ref.RowCount
	if _, err := s.repo.UpdateSync(ctx, sync); err != nil {
		return err
	}
	if err := s.repo.TouchSync(ctx, c.ID, s.now(), SyncSucceeded, nextSyncAt(c, s.now())); err != nil {
		s.log.Warn("connector: touch sync", "connector_id", c.ID, "err", err)
	}
	s.log.Info("connector: sync succeeded", "connector_id", c.ID, "sync_id", sync.ID,
		"dataset_id", ref.DatasetID, "version", ref.VersionNumber, "rows", ref.RowCount)
	return nil
}

// failSync records a failed run and advances the schedule so a broken source is
// retried next interval rather than on every sweep. A nil connector (the lookup
// itself failed) skips the schedule advance.
func (s *Service) failSync(ctx context.Context, sync *Sync, c *Connector, cause error) error {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	sync.Status = SyncFailed
	sync.Error = cause.Error()
	if _, err := s.repo.UpdateSync(writeCtx, sync); err != nil {
		s.log.Error("connector: record failed sync", "sync_id", sync.ID, "err", err)
		return err
	}
	if c != nil {
		if err := s.repo.TouchSync(writeCtx, c.ID, s.now(), SyncFailed, nextSyncAt(c, s.now())); err != nil {
			s.log.Warn("connector: touch failed sync", "connector_id", c.ID, "err", err)
		}
	}
	return cause
}

// GetSync returns a sync run.
func (s *Service) GetSync(ctx context.Context, id uuid.UUID) (*Sync, error) {
	return s.repo.GetSync(ctx, id)
}

// ListSyncs returns a page of a connector's ingest history.
func (s *Service) ListSyncs(ctx context.Context, p SyncListParams) ([]*Sync, int, error) {
	return s.repo.ListSyncs(ctx, p)
}

// nextSyncAt returns the next scheduled sync time, or nil when the connector has
// no armed schedule.
func nextSyncAt(c *Connector, now time.Time) *time.Time {
	d, ok := c.ScheduleInterval()
	if !ok || !c.Enabled {
		return nil
	}
	t := now.Add(d)
	return &t
}

// ── scheduler ────────────────────────────────────────────────────────────────

// StartScheduler fires due schedules on a ticker until the returned stop
// function is called. It is a no-op when the interval is unset or the service is
// not fully wired, so a control plane without object storage still boots.
func (s *Service) StartScheduler() func() {
	if s.sweepInterval <= 0 || s.ready() != nil {
		s.log.Info("connector: scheduler disabled", "interval", s.sweepInterval)
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(s.sweepInterval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				s.Sweep(context.Background())
			}
		}
	}()
	s.log.Info("connector: scheduler started", "interval", s.sweepInterval)
	return func() {
		close(stop)
		<-done
	}
}

// Sweep fires every due scheduled connector once. Exported so a test can drive
// it without a ticker.
func (s *Service) Sweep(ctx context.Context) {
	due, err := s.repo.ListDue(ctx, s.now())
	if err != nil {
		s.log.Error("connector: list due", "err", err)
		return
	}
	for _, c := range due {
		s.fire(ctx, c.ID)
	}
}

// fire triggers a scheduled sync, logging the expected "already in progress"
// refusal at debug rather than error: a slow sync spanning several sweeps hits
// it every tick and it is the concurrency guard working.
func (s *Service) fire(ctx context.Context, connectorID uuid.UUID) {
	_, err := s.Sync(ctx, connectorID, SyncTriggerSchedule, nil)
	if err == nil {
		return
	}
	if de := domerr.As(err); de != nil && de.Code == domerr.CodeConflict {
		s.log.Debug("connector: scheduled sync skipped", "connector_id", connectorID, "reason", err)
		return
	}
	s.log.Error("connector: scheduled sync failed", "connector_id", connectorID, "err", err)
}
