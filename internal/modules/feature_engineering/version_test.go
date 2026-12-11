package feature_engineering

import (
	"bytes"
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/dataset"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeFSStorage struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func newFakeFSStorage() *fakeFSStorage {
	return &fakeFSStorage{objects: map[string][]byte{}}
}

func (s *fakeFSStorage) Put(ctx context.Context, key, ct string, r io.Reader) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.objects[key] = b
	return nil
}

func (s *fakeFSStorage) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.objects[key]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "object not found")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (s *fakeFSStorage) Delete(ctx context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	return nil
}

type fakeFSVersionRepo struct {
	mu       sync.Mutex
	versions map[uuid.UUID]*FeatureSetVersion
	byNum    map[string]uuid.UUID
}

func newFakeFSVersionRepo() *fakeFSVersionRepo {
	return &fakeFSVersionRepo{versions: map[uuid.UUID]*FeatureSetVersion{}, byNum: map[string]uuid.UUID{}}
}

func fsNumKey(fs uuid.UUID, n int) string { return fs.String() + ":" + numStr(n) }

func numStr(n int) string {
	b := make([]byte, 0, 4)
	if n == 0 {
		return "0"
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func (f *fakeFSVersionRepo) Create(ctx context.Context, in fsVersionCreateInput) (*FeatureSetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, dup := f.byNum[fsNumKey(in.FeatureSetID, in.VersionNumber)]; dup {
		return nil, domerr.New(domerr.CodeConflict, "version number already exists for this feature set")
	}
	v := &FeatureSetVersion{
		ID: uuid.New(), FeatureSetID: in.FeatureSetID, VersionNumber: in.VersionNumber,
		DatasetVersionID: in.DatasetVersionID, StorageKey: in.StorageKey,
		RowCount: in.RowCount, SizeBytes: in.SizeBytes, ConfigSnapshot: in.ConfigSnapshot,
		CreatedBy: in.CreatedBy, CreatedAt: time.Now(),
	}
	f.versions[v.ID] = v
	f.byNum[fsNumKey(in.FeatureSetID, in.VersionNumber)] = v.ID
	return v, nil
}

func (f *fakeFSVersionRepo) GetByID(ctx context.Context, id uuid.UUID) (*FeatureSetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.versions[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "feature set version not found")
	}
	cp := *v
	return &cp, nil
}

func (f *fakeFSVersionRepo) List(ctx context.Context, p FeatureSetVersionListParams) ([]*FeatureSetVersion, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []*FeatureSetVersion
	for _, v := range f.versions {
		if v.FeatureSetID != p.FeatureSetID {
			continue
		}
		cp := *v
		all = append(all, &cp)
	}
	// sort by version number desc (simple bubble for small N)
	for i := 0; i < len(all); i++ {
		for j := i + 1; j < len(all); j++ {
			if all[j].VersionNumber > all[i].VersionNumber {
				all[i], all[j] = all[j], all[i]
			}
		}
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

func (f *fakeFSVersionRepo) CountByFeatureSet(ctx context.Context, fsID uuid.UUID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := 0
	for _, v := range f.versions {
		if v.FeatureSetID == fsID {
			c++
		}
	}
	return c, nil
}

func newSvcWithVersions(t *testing.T) (*Service, *fakeVersionSource, *fakeFSStorage) {
	t.Helper()
	dvID := uuid.New()
	dsID := uuid.New()
	vs := &fakeVersionSource{
		version: &dataset.Version{ID: dvID, DatasetID: dsID, VersionNumber: 1, StorageKey: "k"},
		content: "age,city,target\n30,Jakarta,yes\n25,Bandung,no\n40,Surabaya,yes\n",
	}
	svc := NewService(newFakeRepo(), vs, 10)
	svc.SetVersionRepository(newFakeFSVersionRepo())
	st := newFakeFSStorage()
	svc.SetStorage(st)
	return svc, vs, st
}

func TestCreateVersionMaterializes(t *testing.T) {
	ctx := context.Background()
	svc, vs, st := newSvcWithVersions(t)
	fs, err := svc.Create(ctx, CreateInput{
		DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "M",
		Features: []Feature{
			{Column: "age", Name: "age", Role: "numerical"},
			{Column: "city", Name: "city", Role: "categorical", Encoding: EncodingLabel},
		},
		TargetColumn: "target", ProblemType: ProblemClassification,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	v, err := svc.CreateVersion(ctx, CreateVersionInput{FeatureSetID: fs.ID})
	if err != nil {
		t.Fatalf("CreateVersion: %v", err)
	}
	if v.VersionNumber != 1 {
		t.Errorf("version number = %d, want 1", v.VersionNumber)
	}
	if v.RowCount != 3 {
		t.Errorf("row count = %d, want 3", v.RowCount)
	}
	if v.DatasetVersionID != vs.version.ID {
		t.Errorf("lineage: dataset_version_id = %v, want %v", v.DatasetVersionID, vs.version.ID)
	}
	b, ok := st.objects[v.StorageKey]
	if !ok {
		t.Fatal("materialized object not stored")
	}
	// header + 3 rows
	if v.SizeBytes != int64(len(b)) {
		t.Errorf("size_bytes = %d, want %d", v.SizeBytes, len(b))
	}
	if v.ConfigSnapshot == nil {
		t.Error("config snapshot not stored")
	}
	// content: header "age,city,target", first row "30,0,yes"
	out := string(b)
	if !contains(out, "age,city,target") {
		t.Errorf("materialized header missing: %q", out)
	}
	if !contains(out, "30,0,yes") {
		t.Errorf("materialized first row missing label-encoded city: %q", out)
	}
}

func TestCreateVersionSequential(t *testing.T) {
	ctx := context.Background()
	svc, vs, _ := newSvcWithVersions(t)
	fs, _ := svc.Create(ctx, CreateInput{DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "S"})
	v1, err := svc.CreateVersion(ctx, CreateVersionInput{FeatureSetID: fs.ID})
	if err != nil {
		t.Fatalf("v1: %v", err)
	}
	v2, err := svc.CreateVersion(ctx, CreateVersionInput{FeatureSetID: fs.ID})
	if err != nil {
		t.Fatalf("v2: %v", err)
	}
	if v1.VersionNumber != 1 || v2.VersionNumber != 2 {
		t.Errorf("numbers = %d, %d, want 1, 2", v1.VersionNumber, v2.VersionNumber)
	}
}

func TestListVersions(t *testing.T) {
	ctx := context.Background()
	svc, vs, _ := newSvcWithVersions(t)
	fs, _ := svc.Create(ctx, CreateInput{DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "L"})
	for i := 0; i < 3; i++ {
		if _, err := svc.CreateVersion(ctx, CreateVersionInput{FeatureSetID: fs.ID}); err != nil {
			t.Fatalf("CreateVersion: %v", err)
		}
	}
	vs2, total, err := svc.ListVersions(ctx, FeatureSetVersionListParams{FeatureSetID: fs.ID, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if total != 3 || len(vs2) != 3 {
		t.Fatalf("total=%d len=%d, want 3/3", total, len(vs2))
	}
	if vs2[0].VersionNumber != 3 {
		t.Errorf("first = %d, want 3 (newest first)", vs2[0].VersionNumber)
	}
}

func TestDownloadVersion(t *testing.T) {
	ctx := context.Background()
	svc, vs, _ := newSvcWithVersions(t)
	fs, _ := svc.Create(ctx, CreateInput{DatasetID: vs.version.DatasetID, DatasetVersionID: vs.version.ID, Name: "D"})
	v, _ := svc.CreateVersion(ctx, CreateVersionInput{FeatureSetID: fs.ID})
	rc, got, err := svc.DownloadVersion(ctx, v.ID)
	if err != nil {
		t.Fatalf("DownloadVersion: %v", err)
	}
	defer rc.Close()
	if got.ID != v.ID {
		t.Error("download returned wrong version")
	}
	b, _ := io.ReadAll(rc)
	if len(b) == 0 {
		t.Error("downloaded empty content")
	}
}

func TestGetVersionNotFound(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newSvcWithVersions(t)
	_, err := svc.GetVersion(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
