package feature_engineering

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/dataset"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// VersionSource provides access to a dataset version's metadata and frozen
// source file. The concrete implementation is the dataset service.
type VersionSource interface {
	GetVersion(ctx context.Context, versionID uuid.UUID) (*dataset.Version, error)
	OpenVersion(ctx context.Context, versionID uuid.UUID) (io.ReadCloser, *dataset.Version, error)
}

// Service contains the business logic for feature sets.
type Service struct {
	repo     Repository
	versions VersionRepository
	version  VersionSource
	storage  Storage
	preview  int // max sample rows returned by Preview
}

// NewService builds a Service backed by the given repository and version
// source. previewRows caps how many sample rows Preview returns (default 10).
func NewService(r Repository, v VersionSource, previewRows int) *Service {
	if previewRows <= 0 {
		previewRows = 10
	}
	return &Service{repo: r, version: v, preview: previewRows}
}

// SetVersionRepository wires the feature set version repository (P-034).
func (s *Service) SetVersionRepository(v VersionRepository) { s.versions = v }

// SetStorage wires the object storage client used to materialize versions
// (P-034).
func (s *Service) SetStorage(st Storage) { s.storage = st }

// Create validates input and creates a new feature set in the draft state.
// The dataset version must belong to the dataset family given in in.DatasetID.
func (s *Service) Create(ctx context.Context, in CreateInput) (*FeatureSet, error) {
	if s.version == nil {
		return nil, domerr.New(domerr.CodeInternal, "version source is not configured")
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := ValidateName(in.Name); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.DatasetVersionID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "dataset_version_id is required")
	}
	if !in.ProblemType.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid problem_type")
	}
	if in.ProblemType != "" && in.TargetColumn == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "target_column is required when problem_type is set")
	}
	if in.Features == nil {
		in.Features = []Feature{}
	}
	if details := validateFeatures(in.Features, in.TargetColumn); len(details) > 0 {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "feature set validation failed", details...)
	}
	// Verify the version exists and belongs to the given dataset family.
	v, err := s.version.GetVersion(ctx, in.DatasetVersionID)
	if err != nil {
		return nil, err
	}
	if in.DatasetID != (uuid.UUID{}) && v.DatasetID != in.DatasetID {
		return nil, domerr.New(domerr.CodeNotFound, "dataset version does not belong to this dataset")
	}
	if details := ValidateTransformColumns(in.Features, in.TargetColumn, columnSet(v)); len(details) > 0 {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "feature set validation failed", details...)
	}
	return s.repo.Create(ctx, in)
}

// columnSet is the set of column names in a dataset version's schema snapshot.
func columnSet(v *dataset.Version) map[string]bool {
	cols := make(map[string]bool, len(v.SchemaSnapshot))
	for _, c := range v.SchemaSnapshot {
		cols[c.Name] = true
	}
	return cols
}

// Get returns the feature set with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*FeatureSet, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of feature sets. When DatasetVersionID is set, only
// feature sets for that version are returned; otherwise all feature sets for
// the dataset family (DatasetID) are returned via a join.
func (s *Service) List(ctx context.Context, p ListParams) ([]*FeatureSet, int, error) {
	if p.DatasetID == (uuid.UUID{}) && p.DatasetVersionID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "dataset_id or dataset_version_id is required")
	}
	return s.repo.List(ctx, p)
}

// Update applies a partial update.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*FeatureSet, error) {
	if in.Name != nil {
		if err := ValidateName(*in.Name); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	if in.ProblemType != nil && !in.ProblemType.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid problem_type")
	}
	if in.Features != nil {
		// Determine current target column for leakage check when only features
		// are being updated.
		target := ""
		existing, existingErr := s.repo.GetByID(ctx, id)
		switch {
		case in.TargetColumn != nil:
			target = *in.TargetColumn
		case existingErr == nil:
			target = existing.TargetColumn
		}
		if details := validateFeatures(*in.Features, target); len(details) > 0 {
			return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "feature set validation failed", details...)
		}
		if existingErr == nil && s.version != nil {
			v, err := s.version.GetVersion(ctx, existing.DatasetVersionID)
			if err != nil {
				return nil, err
			}
			if details := ValidateTransformColumns(*in.Features, target, columnSet(v)); len(details) > 0 {
				return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "feature set validation failed", details...)
			}
		}
	}
	if in.Status != nil && !in.Status.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid status")
	}
	return s.repo.Update(ctx, id, in)
}

// Delete soft-deletes a feature set.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

// CreateVersion materializes the feature set definition into a model-ready CSV
// stored in object storage and records an immutable version with lineage to
// the source dataset version (P-034). Version numbers are assigned
// sequentially. The feature set definition snapshot is stored with the
// version for reproduction.
func (s *Service) CreateVersion(ctx context.Context, in CreateVersionInput) (*FeatureSetVersion, error) {
	if s.versions == nil {
		return nil, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	if s.storage == nil {
		return nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	if in.FeatureSetID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "feature_set_id is required")
	}
	fs, err := s.repo.GetByID(ctx, in.FeatureSetID)
	if err != nil {
		return nil, err
	}
	rc, ver, err := s.version.OpenVersion(ctx, fs.DatasetVersionID)
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	count, err := s.versions.CountByFeatureSet(ctx, in.FeatureSetID)
	if err != nil {
		return nil, err
	}
	number := count + 1
	key := versionStorageKey(in.FeatureSetID, number)

	// reference_time is frozen to the source dataset version's creation time so
	// re-materializing this version tomorrow reproduces today's values byte for
	// byte. Serving substitutes the live request time instead (P-088).
	refTime := ver.CreatedAt.UTC()
	program, err := CompileProgram(fs, refTime)
	if err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}

	var buf bytes.Buffer
	rowCount, err := materializeCSV(fs, rc, &buf, refTime)
	if err != nil {
		return nil, err
	}
	sizeBytes := int64(buf.Len())
	if err := s.storage.Put(ctx, key, "text/csv", &buf); err != nil {
		return nil, fmt.Errorf("feature_engineering: materialize version: %w", err)
	}
	snap, err := configSnapshot(fs)
	if err != nil {
		_ = s.storage.Delete(ctx, key)
		return nil, err
	}
	programMap, err := program.Map()
	if err != nil {
		_ = s.storage.Delete(ctx, key)
		return nil, err
	}
	v, err := s.versions.Create(ctx, fsVersionCreateInput{
		FeatureSetID:     in.FeatureSetID,
		VersionNumber:    number,
		DatasetVersionID: ver.ID,
		StorageKey:       key,
		RowCount:         rowCount,
		SizeBytes:        sizeBytes,
		ConfigSnapshot:   snap,
		TransformProgram: programMap,
		ReferenceTime:    refTime,
		CreatedBy:        in.CreatedBy,
	})
	if err != nil {
		_ = s.storage.Delete(ctx, key) // best-effort cleanup
		return nil, err
	}
	return v, nil
}

// GetVersion returns a feature set version by id.
func (s *Service) GetVersion(ctx context.Context, id uuid.UUID) (*FeatureSetVersion, error) {
	if s.versions == nil {
		return nil, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	return s.versions.GetByID(ctx, id)
}

// ListVersions returns a page of versions for a feature set, newest first.
func (s *Service) ListVersions(ctx context.Context, p FeatureSetVersionListParams) ([]*FeatureSetVersion, int, error) {
	if s.versions == nil {
		return nil, 0, domerr.New(domerr.CodeInternal, "version repository is not configured")
	}
	if p.FeatureSetID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "feature_set_id is required")
	}
	return s.versions.List(ctx, p)
}

// DownloadVersion opens a streaming reader for a materialized feature set
// version. The caller must close the reader.
func (s *Service) DownloadVersion(ctx context.Context, versionID uuid.UUID) (io.ReadCloser, *FeatureSetVersion, error) {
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

// PreviewRow is a single transformed sample row.
type PreviewRow struct {
	Features map[string]any `json:"features"`
	Target   any            `json:"target,omitempty"`
}

// PreviewResult is the output of a preview transform.
type PreviewResult struct {
	FeatureSetID uuid.UUID    `json:"feature_set_id"`
	Columns      []string     `json:"columns"`
	Rows         []PreviewRow `json:"rows"`
}

// Preview streams the dataset version's source file, projects the configured
// feature columns and target, and returns up to N transformed sample rows.
// Encoding/scaling are applied in a simplified form suitable for inspection:
// numeric features are parsed to float64 (passthrough), categorical features
// are label-encoded by the order they first appear, derived features (P-088)
// are evaluated against the same reference time materialization would use, and
// the target is parsed when the problem type is classification/regression.
func (s *Service) Preview(ctx context.Context, featureSetID uuid.UUID) (*PreviewResult, error) {
	if s.version == nil {
		return nil, domerr.New(domerr.CodeInternal, "version source is not configured")
	}
	fs, err := s.repo.GetByID(ctx, featureSetID)
	if err != nil {
		return nil, err
	}
	rc, ver, err := s.version.OpenVersion(ctx, fs.DatasetVersionID)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return transformPreview(fs, rc, s.preview, ver.CreatedAt)
}

// rowProjection resolves a feature set's output layout against a CSV header:
// the source-column position of each mapped feature (-1 for derived features),
// the output column names, and the target column position.
type rowProjection struct {
	header       []string
	featureIdx   []int
	featureNames []string
	targetPos    int
	program      *TransformProgram
}

// project validates the feature set against the CSV header and compiles its
// derived features. refTime is the instant reference_time resolves to.
func project(fs *FeatureSet, header []string, refTime time.Time) (*rowProjection, error) {
	idx := map[string]int{}
	for i, h := range header {
		idx[strings.TrimSpace(h)] = i
	}
	p := &rowProjection{
		header:       header,
		featureIdx:   make([]int, 0, len(fs.Features)),
		featureNames: make([]string, 0, len(fs.Features)),
		targetPos:    -1,
	}
	for _, f := range fs.Features {
		p.featureNames = append(p.featureNames, f.OutputName())
		if f.IsDerived() {
			p.featureIdx = append(p.featureIdx, -1)
			continue
		}
		pos, ok := idx[f.Column]
		if !ok {
			return nil, domerr.New(domerr.CodeInvalidInput,
				fmt.Sprintf("feature column %q not found in dataset version", f.Column))
		}
		p.featureIdx = append(p.featureIdx, pos)
	}
	if fs.TargetColumn != "" {
		pos, ok := idx[fs.TargetColumn]
		if !ok {
			return nil, domerr.New(domerr.CodeInvalidInput,
				fmt.Sprintf("target column %q not found in dataset version", fs.TargetColumn))
		}
		p.targetPos = pos
	}
	prog, err := CompileProgram(fs, refTime)
	if err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	for _, tf := range prog.Features {
		for _, col := range tf.Expr.Columns() {
			if _, ok := idx[col]; !ok {
				return nil, domerr.New(domerr.CodeInvalidInput,
					fmt.Sprintf("transform %q reads column %q which is not in the dataset version", tf.Name, col))
			}
		}
	}
	p.program = prog
	return p, nil
}

// columns is the output column order: feature names then target.
func (p *rowProjection) columns(targetColumn string) []string {
	out := append([]string{}, p.featureNames...)
	if targetColumn != "" {
		out = append(out, targetColumn)
	}
	return out
}

// rowMap materializes a record as a column-name -> cell map for the transform
// evaluator. It is only built when the feature set has derived features.
func (p *rowProjection) rowMap(rec []string) map[string]string {
	if p.program.IsEmpty() {
		return nil
	}
	m := make(map[string]string, len(p.header))
	for i, h := range p.header {
		if i < len(rec) {
			m[strings.TrimSpace(h)] = rec[i]
		}
	}
	return m
}

// derived evaluates the program against one record, returning output name ->
// value. Errors other than nulls abort the whole read: a broken expression
// must not silently produce a column of fill values the model would learn from.
func (p *rowProjection) derived(rec []string, refTime time.Time) (map[string]string, error) {
	if p.program.IsEmpty() {
		return nil, nil
	}
	row := p.rowMap(rec)
	out := make(map[string]string, len(p.program.Features))
	for _, tf := range p.program.Features {
		v, err := evalTransform(tf, row, refTime)
		if err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
		out[tf.Name] = v
	}
	return out, nil
}

// transformPreview reads up to limit data rows from r and projects the feature
// set's configured columns into transformed sample rows.
func transformPreview(fs *FeatureSet, r io.Reader, limit int, refTime time.Time) (*PreviewResult, error) {
	rd := csv.NewReader(r)
	rd.FieldsPerRecord = -1
	header, err := rd.Read()
	if err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, "cannot read CSV header: "+err.Error())
	}
	p, err := project(fs, header, refTime)
	if err != nil {
		return nil, err
	}

	// Label encoders per categorical column (index by appearance order).
	labelEncoders := map[string]map[string]int{}
	rows := []PreviewRow{}
	for n := 0; n < limit; n++ {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		derived, err := p.derived(rec, refTime)
		if err != nil {
			return nil, err
		}
		feats := map[string]any{}
		for i, f := range fs.Features {
			name := p.featureNames[i]
			if f.IsDerived() {
				feats[name] = previewNumber(derived[name])
				continue
			}
			raw := ""
			if pos := p.featureIdx[i]; pos < len(rec) {
				raw = rec[pos]
			}
			val, err := transformValue(f, raw, labelEncoders)
			if err != nil {
				val = raw
			}
			feats[name] = val
		}
		row := PreviewRow{Features: feats}
		if p.targetPos >= 0 && p.targetPos < len(rec) {
			row.Target = parseTarget(rec[p.targetPos], fs.ProblemType)
		}
		rows = append(rows, row)
	}
	return &PreviewResult{
		FeatureSetID: fs.ID,
		Columns:      p.columns(fs.TargetColumn),
		Rows:         rows,
	}, nil
}

// previewNumber renders a derived cell as a JSON number, or null when the
// feature evaluated to an empty (nullable) value.
func previewNumber(cell string) any {
	if cell == "" {
		return nil
	}
	if v, err := strconv.ParseFloat(cell, 64); err == nil {
		return v
	}
	return cell
}

func transformValue(f Feature, raw string, labelEncoders map[string]map[string]int) (any, error) {
	if raw == "" {
		if f.Nullable {
			return nil, nil
		}
		return f.FillValue, nil
	}
	switch f.Role {
	case "numerical":
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, err
		}
		return v, nil
	case "boolean":
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true", "1", "yes", "y":
			return true, nil
		case "false", "0", "no", "n":
			return false, nil
		}
		return nil, fmt.Errorf("invalid boolean")
	case "categorical":
		enc := labelEncoders[f.Column]
		if enc == nil {
			enc = map[string]int{}
			labelEncoders[f.Column] = enc
		}
		if _, ok := enc[raw]; !ok {
			enc[raw] = len(enc)
		}
		return enc[raw], nil
	default: // datetime, text, and anything else: passthrough as string
		return raw, nil
	}
}

func parseTarget(raw string, pt ProblemType) any {
	if raw == "" {
		return nil
	}
	if pt == ProblemRegression {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			return v
		}
	}
	return raw
}
