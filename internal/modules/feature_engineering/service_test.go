package feature_engineering

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/dataset"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeRepo struct {
	items  map[uuid.UUID]*FeatureSet
	byName map[string]uuid.UUID // key datasetVersionID:name
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{items: map[uuid.UUID]*FeatureSet{}, byName: map[string]uuid.UUID{}}
}

func fsKey(dv uuid.UUID, name string) string { return dv.String() + ":" + name }

func (f *fakeRepo) Create(ctx context.Context, in CreateInput) (*FeatureSet, error) {
	if _, dup := f.byName[fsKey(in.DatasetVersionID, in.Name)]; dup {
		return nil, domerr.New(domerr.CodeConflict, "feature set name already exists for this dataset version")
	}
	fs := &FeatureSet{
		ID: uuid.New(), DatasetVersionID: in.DatasetVersionID, Name: in.Name,
		Description: in.Description, Features: in.Features, TargetColumn: in.TargetColumn,
		ProblemType: in.ProblemType, Status: StatusDraft, Version: 1,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if fs.Features == nil {
		fs.Features = []Feature{}
	}
	f.items[fs.ID] = fs
	f.byName[fsKey(in.DatasetVersionID, in.Name)] = fs.ID
	return fs, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*FeatureSet, error) {
	fs, ok := f.items[id]
	if !ok || fs.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "feature set not found")
	}
	cp := *fs
	return &cp, nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*FeatureSet, int, error) {
	var all []*FeatureSet
	for _, fs := range f.items {
		if fs.DeletedAt != nil {
			continue
		}
		if p.DatasetVersionID != (uuid.UUID{}) && fs.DatasetVersionID != p.DatasetVersionID {
			continue
		}
		cp := *fs
		all = append(all, &cp)
	}
	total := len(all)
	p.Normalize()
	start := p.Offset()
	if start > total {
		start = total
	}
	end := start + p.PageSize
	if end > total {
		end = total
	}
	return all[start:end], total, nil
}

func (f *fakeRepo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*FeatureSet, error) {
	fs, ok := f.items[id]
	if !ok || fs.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "feature set not found")
	}
	if in.Name != nil {
		fs.Name = *in.Name
	}
	if in.Description != nil {
		fs.Description = *in.Description
	}
	if in.Features != nil {
		fs.Features = *in.Features
	}
	if in.TargetColumn != nil {
		fs.TargetColumn = *in.TargetColumn
	}
	if in.ProblemType != nil {
		fs.ProblemType = *in.ProblemType
	}
	if in.Status != nil {
		fs.Status = *in.Status
	}
	cp := *fs
	return &cp, nil
}

func (f *fakeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	fs, ok := f.items[id]
	if !ok || fs.DeletedAt != nil {
		return domerr.New(domerr.CodeNotFound, "feature set not found")
	}
	now := time.Now()
	fs.DeletedAt = &now
	fs.Status = StatusDeprecated
	return nil
}

// fakeVersionSource satisfies VersionSource without touching real storage.
type fakeVersionSource struct {
	version *dataset.Version
	content string
}

func (f *fakeVersionSource) GetVersion(ctx context.Context, id uuid.UUID) (*dataset.Version, error) {
	if f.version == nil || f.version.ID != id {
		return nil, domerr.New(domerr.CodeNotFound, "dataset version not found")
	}
	return f.version, nil
}

func (f *fakeVersionSource) OpenVersion(ctx context.Context, id uuid.UUID) (io.ReadCloser, *dataset.Version, error) {
	if f.version == nil || f.version.ID != id {
		return nil, nil, domerr.New(domerr.CodeNotFound, "dataset version not found")
	}
	return io.NopCloser(bytes.NewReader([]byte(f.content))), f.version, nil
}

func newSvc(t *testing.T) (*Service, *fakeRepo, *fakeVersionSource) {
	t.Helper()
	repo := newFakeRepo()
	dvID := uuid.New()
	dsID := uuid.New()
	vs := &fakeVersionSource{
		version: &dataset.Version{ID: dvID, DatasetID: dsID, VersionNumber: 1, StorageKey: "k"},
		content: "age,city,target\n30,Jakarta,yes\n25,Bandung,no\n40,Surabaya,yes\n",
	}
	svc := NewService(repo, vs, 10)
	return svc, repo, vs
}

func TestCreateFeatureSet(t *testing.T) {
	ctx := context.Background()
	svc, repo, vs := newSvc(t)
	fs, err := svc.Create(ctx, CreateInput{
		DatasetID:        vs.version.DatasetID,
		DatasetVersionID: vs.version.ID,
		Name:             "FS1",
		Features: []Feature{
			{Column: "age", Name: "age", Role: "numerical", Encoding: EncodingNone, Scaling: ScalingStandard},
			{Column: "city", Name: "city", Role: "categorical", Encoding: EncodingLabel, Scaling: ScalingNone},
		},
		TargetColumn: "target",
		ProblemType:  ProblemClassification,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if fs.Status != StatusDraft {
		t.Errorf("status = %q, want draft", fs.Status)
	}
	if len(fs.Features) != 2 {
		t.Errorf("features len = %d, want 2", len(fs.Features))
	}
	_ = repo
}

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	svc, _, vs := newSvc(t)
	dsID := vs.version.DatasetID
	dvID := vs.version.ID
	// empty name
	if _, err := svc.Create(ctx, CreateInput{DatasetID: dsID, DatasetVersionID: dvID, Name: "  "}); err == nil {
		t.Fatal("expected error for empty name")
	}
	// missing version
	if _, err := svc.Create(ctx, CreateInput{DatasetID: dsID, Name: "X"}); err == nil {
		t.Fatal("expected error for missing dataset_version_id")
	}
	// problem type without target
	if _, err := svc.Create(ctx, CreateInput{DatasetID: dsID, DatasetVersionID: dvID, Name: "X", ProblemType: ProblemClassification}); err == nil {
		t.Fatal("expected error for problem type without target")
	}
	// leakage: target in features
	if _, err := svc.Create(ctx, CreateInput{
		DatasetID: dsID, DatasetVersionID: dvID, Name: "L", TargetColumn: "target", ProblemType: ProblemClassification,
		Features: []Feature{{Column: "target", Name: "t", Role: "categorical", Encoding: EncodingLabel}},
	}); err == nil {
		t.Fatal("expected leakage error")
	}
	// invalid role
	if _, err := svc.Create(ctx, CreateInput{
		DatasetID: dsID, DatasetVersionID: dvID, Name: "R",
		Features: []Feature{{Column: "age", Role: "bogus"}},
	}); err == nil {
		t.Fatal("expected error for invalid role")
	}
}

func TestCreateVersionBelongsToDataset(t *testing.T) {
	ctx := context.Background()
	svc, _, vs := newSvc(t)
	// wrong dataset id
	_, err := svc.Create(ctx, CreateInput{
		DatasetID: uuid.New(), DatasetVersionID: vs.version.ID, Name: "X",
		Features: []Feature{{Column: "age", Role: "numerical"}},
	})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for mismatched dataset, got %v", err)
	}
}

func TestCreateNameConflictPerVersion(t *testing.T) {
	ctx := context.Background()
	svc, _, vs := newSvc(t)
	if _, err := svc.Create(ctx, CreateInput{DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "Dup"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(ctx, CreateInput{DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "Dup"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestPreviewTransform(t *testing.T) {
	ctx := context.Background()
	svc, _, vs := newSvc(t)
	fs, err := svc.Create(ctx, CreateInput{
		DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "P",
		Features: []Feature{
			{Column: "age", Name: "age", Role: "numerical", Encoding: EncodingNone, Scaling: ScalingStandard},
			{Column: "city", Name: "city", Role: "categorical", Encoding: EncodingLabel, Scaling: ScalingNone},
		},
		TargetColumn: "target",
		ProblemType:  ProblemClassification,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	res, err := svc.Preview(ctx, fs.ID)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(res.Rows) != 3 {
		t.Errorf("rows = %d, want 3", len(res.Rows))
	}
	if len(res.Columns) != 3 {
		t.Errorf("columns = %d, want 3 (2 features + target)", len(res.Columns))
	}
	first := res.Rows[0]
	age, ok := first.Features["age"].(float64)
	if !ok || age != 30 {
		t.Errorf("age feature = %v, want 30", first.Features["age"])
	}
	city, ok := first.Features["city"].(int)
	if !ok || city != 0 {
		t.Errorf("city label = %v, want 0 for first category", first.Features["city"])
	}
	if first.Target != "yes" {
		t.Errorf("target = %v, want yes", first.Target)
	}
	// second city should be label 1
	city2, _ := res.Rows[1].Features["city"].(int)
	if city2 != 1 {
		t.Errorf("city label row2 = %v, want 1", city2)
	}
}

func TestPreviewMissingColumn(t *testing.T) {
	ctx := context.Background()
	svc, _, vs := newSvc(t)
	fs, err := svc.Create(ctx, CreateInput{
		DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "PM",
		Features: []Feature{{Column: "nope", Name: "nope", Role: "numerical"}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	_, err = svc.Preview(ctx, fs.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for missing column, got %v", err)
	}
}

func TestListRequiresDatasetOrVersion(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newSvc(t)
	if _, _, err := svc.List(ctx, ListParams{Page: 1, PageSize: 10}); err == nil {
		t.Fatal("expected error when neither dataset_id nor dataset_version_id set")
	}
}

func TestUpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	svc, _, vs := newSvc(t)
	fs, _ := svc.Create(ctx, CreateInput{DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "U"})
	newName := "U2"
	updated, err := svc.Update(ctx, fs.ID, UpdateInput{Name: &newName})
	if err != nil || updated.Name != "U2" {
		t.Fatalf("update: %v name=%q", err, updated.Name)
	}
	if err := svc.Delete(ctx, fs.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, err = svc.Get(ctx, fs.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}
