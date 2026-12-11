package dataset

import (
	"context"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Storage is the object-storage abstraction used by the dataset module. The
// concrete implementation is internal/pkg/storage.Client.
type Storage interface {
	Put(ctx context.Context, key, contentType string, r io.Reader) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Copy(ctx context.Context, srcKey, dstKey string) error
	Delete(ctx context.Context, key string) error
}

// Service contains the business logic for datasets.
type Service struct {
	repo     Repository
	versions VersionRepository
	storage  Storage
	profiler *Profiler
	maxBytes int64
}

// NewService builds a Service backed by the given repository and storage. When
// storage is nil, upload/download return a clear configuration error. The
// profiler is used by Validate (P-031); when nil a default Profiler is used.
// Versions repo is wired via SetVersionRepository (P-032) to keep P-030 callers
// backward compatible.
func NewService(r Repository, storage Storage, maxUploadBytes int64) *Service {
	if maxUploadBytes <= 0 {
		maxUploadBytes = 512 << 20 // 512 MiB default
	}
	return &Service{repo: r, storage: storage, profiler: NewProfiler(0), maxBytes: maxUploadBytes}
}

// SetProfiler overrides the default profiler (used by tests).
func (s *Service) SetProfiler(p *Profiler) { s.profiler = p }

// SetVersionRepository wires the version repository (P-032).
func (s *Service) SetVersionRepository(v VersionRepository) { s.versions = v }

// stagingKey builds the object storage key for an uploaded dataset's staged
// source file: staging/{workspace_id}/{dataset_id}/{filename}. The dataset id
// is generated before upload so the key is stable.
func stagingKey(workspaceID, datasetID uuid.UUID, filename string) string {
	safe := filename
	if safe == "" {
		safe = "source.csv"
	}
	return path.Join("staging", workspaceID.String(), datasetID.String(), safe)
}

// versionStorageKey builds the immutable storage key for a frozen version:
// versions/{dataset_id}/v{n}/{filename}. The filename is reused from the
// staged source key so the original extension is preserved.
func versionStorageKey(datasetID uuid.UUID, number int, stagedKey string) string {
	filename := path.Base(stagedKey)
	if filename == "" || filename == "." || filename == "/" {
		filename = "source.csv"
	}
	return path.Join("versions", datasetID.String(), fmt.Sprintf("v%d", number), filename)
}

// Upload stages the file in object storage and creates the dataset record.
// The reader is consumed regardless of whether the DB insert succeeds; on DB
// failure the staged object is deleted to avoid orphans.
func (s *Service) Upload(ctx context.Context, in UploadInput, filename string, r io.Reader) (*Dataset, error) {
	if s.storage == nil {
		return nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := ValidateName(in.Name); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if in.Source == "" {
		in.Source = SourceUpload
	}
	if !in.Source.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid source")
	}
	if in.Format == "" {
		in.Format = "csv"
	}
	datasetID := uuid.New()
	in.StorageKey = stagingKey(in.WorkspaceID, datasetID, filename)

	if err := s.storage.Put(ctx, in.StorageKey, "text/csv", r); err != nil {
		return nil, fmt.Errorf("dataset: stage upload: %w", err)
	}

	d, err := s.repo.Create(ctx, in)
	if err != nil {
		// Best-effort cleanup of the staged object.
		_ = s.storage.Delete(ctx, in.StorageKey)
		return nil, err
	}
	return d, nil
}

// Ingest turns a pulled CSV into a committed dataset version. It is the entry
// point a connector sync (P-085) drives, and it reuses the same
// stage → validate → freeze pipeline an interactive upload takes, so a
// connector-produced version is indistinguishable from a hand-uploaded one and
// is subject to the same validation gate.
//
// With a nil DatasetID a new family is created; otherwise a new version is
// appended to the existing family. A dataset whose profile fails validation is
// not frozen — Ingest returns the validation error and no version, exactly as
// an interactive upload would leave the family in `failed`.
func (s *Service) Ingest(ctx context.Context, in IngestInput, filename string, r io.Reader) (*Dataset, *Version, error) {
	if s.storage == nil {
		return nil, nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	if s.versions == nil {
		return nil, nil, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}

	var d *Dataset
	if in.DatasetID == nil {
		// New family: Upload stages the file and creates the record with
		// source=connector, then we validate before freezing v1.
		var err error
		d, err = s.Upload(ctx, UploadInput{
			WorkspaceID: in.WorkspaceID,
			Name:        in.Name,
			Description: in.Description,
			Source:      SourceConnector,
			CreatedBy:   in.CreatedBy,
			IsSample:    in.IsSample,
		}, filename, r)
		if err != nil {
			return nil, nil, err
		}
	} else {
		// Existing family: re-stage the pulled file onto the family's staging key
		// and re-profile, so the new version reflects the fresh pull.
		existing, err := s.repo.GetByID(ctx, *in.DatasetID)
		if err != nil {
			return nil, nil, err
		}
		if existing.WorkspaceID != in.WorkspaceID {
			return nil, nil, domerr.New(domerr.CodeInvalidInput, "dataset belongs to a different workspace")
		}
		if existing.StorageKey == "" {
			return nil, nil, domerr.New(domerr.CodeInvalidInput, "target dataset has no staging key")
		}
		if err := s.storage.Put(ctx, existing.StorageKey, "text/csv", r); err != nil {
			return nil, nil, fmt.Errorf("dataset: stage ingest: %w", err)
		}
		d = existing
	}

	validated, err := s.Validate(ctx, d.ID)
	if err != nil {
		return nil, nil, err
	}
	if validated.Status != StatusValidated {
		return validated, nil, domerr.New(domerr.CodeInvalidInput,
			"ingested data failed validation; no version was committed")
	}
	v, err := s.CreateVersion(ctx, CreateVersionInput{DatasetID: d.ID, CreatedBy: in.CreatedBy})
	if err != nil {
		return nil, nil, err
	}
	return validated, v, nil
}

// Get returns the dataset with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Dataset, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of datasets within a workspace.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Dataset, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.List(ctx, p)
}

// Download opens a streaming reader for the dataset's staged source file. The
// caller must close the reader.
func (s *Service) Download(ctx context.Context, id uuid.UUID) (io.ReadCloser, *Dataset, error) {
	if s.storage == nil {
		return nil, nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if d.StorageKey == "" {
		return nil, nil, domerr.New(domerr.CodeNotFound, "dataset has no staged file")
	}
	rc, err := s.storage.Get(ctx, d.StorageKey)
	if err != nil {
		return nil, nil, err
	}
	return rc, d, nil
}

// Delete soft-deletes a dataset. The staged object is left in place so
// committed versions remain reproducible; lifecycle rules clean staging.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

// Validate streams the staged source file, runs schema detection, quality
// checks, and statistics, then persists the results and transitions the
// dataset to validated (no issues) or failed (issues found). The report is
// stored even when validation fails so users can inspect and fix issues.
func (s *Service) Validate(ctx context.Context, id uuid.UUID) (*Dataset, error) {
	if s.storage == nil {
		return nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.StorageKey == "" {
		return nil, domerr.New(domerr.CodeNotFound, "dataset has no staged file")
	}
	// Mark as validating so callers can observe progress.
	if _, err := s.repo.UpdateStatus(ctx, id, StatusValidating); err != nil {
		return nil, err
	}
	rc, err := s.storage.Get(ctx, d.StorageKey)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	schema, stats, report, err := s.profiler.Profile(rc)
	if err != nil {
		_, _ = s.repo.UpdateStatus(ctx, id, StatusFailed)
		return nil, err
	}
	status := StatusValidated
	if !report.Passed {
		status = StatusFailed
	}
	statsMap, err := statsToMap(stats)
	if err != nil {
		return nil, err
	}
	reportMap, err := reportToMap(report)
	if err != nil {
		return nil, err
	}
	return s.repo.UpdateProfile(ctx, id, ProfileUpdate{
		Status:         status,
		SchemaSnapshot: schema,
		Statistics:     statsMap,
		Validation:     reportMap,
		RowCount:       stats.RowCount,
	})
}

// GetStats returns the dataset record with computed statistics populated.
func (s *Service) GetStats(ctx context.Context, id uuid.UUID) (*Dataset, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Status == StatusUploaded {
		return nil, domerr.New(domerr.CodeInvalidInput, "dataset has not been validated yet")
	}
	return d, nil
}

// GetValidation returns the dataset record with the validation report populated.
func (s *Service) GetValidation(ctx context.Context, id uuid.UUID) (*Dataset, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Status == StatusUploaded {
		return nil, domerr.New(domerr.CodeInvalidInput, "dataset has not been validated yet")
	}
	return d, nil
}

// CreateVersion freezes a new immutable dataset version (P-032). The staged
// source object is copied to a versioned storage key and a version record is
// inserted with the current schema snapshot and row count. Only validated
// datasets can be versioned. Version numbers are assigned sequentially.
func (s *Service) CreateVersion(ctx context.Context, in CreateVersionInput) (*Version, error) {
	if s.versions == nil {
		return nil, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	if s.storage == nil {
		return nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	if in.DatasetID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "dataset_id is required")
	}
	d, err := s.repo.GetByID(ctx, in.DatasetID)
	if err != nil {
		return nil, err
	}
	if d.Status != StatusValidated {
		return nil, domerr.New(domerr.CodeInvalidInput, "only validated datasets can be versioned")
	}
	count, err := s.versions.CountByDataset(ctx, in.DatasetID)
	if err != nil {
		return nil, err
	}
	number := count + 1
	versionKey := versionStorageKey(in.DatasetID, number, d.StorageKey)
	if err := s.storage.Copy(ctx, d.StorageKey, versionKey); err != nil {
		return nil, fmt.Errorf("dataset: freeze version: %w", err)
	}
	v, err := s.versions.Create(ctx, versionCreateInput{
		DatasetID:      in.DatasetID,
		VersionNumber:  number,
		StorageKey:     versionKey,
		SchemaSnapshot: d.SchemaSnapshot,
		RowCount:       d.RowCount,
		SizeBytes:      d.SizeBytes,
		CreatedBy:      in.CreatedBy,
	})
	if err != nil {
		_ = s.storage.Delete(ctx, versionKey) // best-effort cleanup of the copied object
		return nil, err
	}
	return v, nil
}

// GetVersion returns a dataset version by id.
func (s *Service) GetVersion(ctx context.Context, id uuid.UUID) (*Version, error) {
	if s.versions == nil {
		return nil, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	return s.versions.GetByID(ctx, id)
}

// OpenVersion opens a streaming reader for a dataset version's frozen source
// file. Used by the feature engineering module (P-033) to preview transforms.
// The caller must close the reader.
func (s *Service) OpenVersion(ctx context.Context, versionID uuid.UUID) (io.ReadCloser, *Version, error) {
	if s.versions == nil {
		return nil, nil, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	if s.storage == nil {
		return nil, nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	v, err := s.versions.GetByID(ctx, versionID)
	if err != nil {
		return nil, nil, err
	}
	rc, err := s.storage.Get(ctx, v.StorageKey)
	if err != nil {
		return nil, nil, err
	}
	return rc, v, nil
}

// ListVersions returns a page of versions for a dataset, newest first.
func (s *Service) ListVersions(ctx context.Context, p VersionListParams) ([]*Version, int, error) {
	if s.versions == nil {
		return nil, 0, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	if p.DatasetID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "dataset_id is required")
	}
	return s.versions.List(ctx, p)
}

// MaxUploadBytes returns the configured upload size limit in bytes.
func (s *Service) MaxUploadBytes() int64 { return s.maxBytes }

// now is overridable in tests via package-level stub.
var now = func() time.Time { return time.Now().UTC() }
