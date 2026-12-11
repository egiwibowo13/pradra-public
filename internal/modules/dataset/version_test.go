package dataset

import (
	"bytes"
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeVersionRepo struct {
	mu       sync.Mutex
	versions map[uuid.UUID]*Version
	byNum    map[string]uuid.UUID // key datasetID:number
}

func newFakeVersionRepo() *fakeVersionRepo {
	return &fakeVersionRepo{versions: map[uuid.UUID]*Version{}, byNum: map[string]uuid.UUID{}}
}

func numKey(ds uuid.UUID, n int) string { return ds.String() + ":" + uuidInt(n) }

func uuidInt(n int) string {
	// cheap unique string   for the key
	return string(rune('0' + n)) // n is small in tests
}

func (f *fakeVersionRepo) Create(ctx context.Context, in versionCreateInput) (*Version, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, dup := f.byNum[numKey(in.DatasetID, in.VersionNumber)]; dup {
		return nil, domerr.New(domerr.CodeConflict, "version number already exists for this dataset")
	}
	v := &Version{
		ID: uuid.New(), DatasetID: in.DatasetID, VersionNumber: in.VersionNumber,
		StorageKey: in.StorageKey, SchemaSnapshot: in.SchemaSnapshot,
		RowCount: in.RowCount, SizeBytes: in.SizeBytes, CreatedBy: in.CreatedBy,
		CreatedAt: time.Now(),
	}
	f.versions[v.ID] = v
	f.byNum[numKey(in.DatasetID, in.VersionNumber)] = v.ID
	return v, nil
}

func (f *fakeVersionRepo) GetByID(ctx context.Context, id uuid.UUID) (*Version, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.versions[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "dataset version not found")
	}
	cp := *v
	return &cp, nil
}

func (f *fakeVersionRepo) GetByVersion(ctx context.Context, ds uuid.UUID, n int) (*Version, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.byNum[numKey(ds, n)]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "dataset version not found")
	}
	cp := *f.versions[id]
	return &cp, nil
}

func (f *fakeVersionRepo) List(ctx context.Context, p VersionListParams) ([]*Version, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []*Version
	for _, v := range f.versions {
		if v.DatasetID != p.DatasetID {
			continue
		}
		cp := *v
		all = append(all, &cp)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].VersionNumber > all[j].VersionNumber })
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

func (f *fakeVersionRepo) CountByDataset(ctx context.Context, ds uuid.UUID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := 0
	for _, v := range f.versions {
		if v.DatasetID == ds {
			c++
		}
	}
	return c, nil
}

func TestCreateVersionFreezesAndCopies(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	vrepo := newFakeVersionRepo()
	svc := NewService(repo, st, 1<<20)
	svc.SetVersionRepository(vrepo)
	ws := uuid.New()
	d, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "V"}, "v.csv",
		bytes.NewReader([]byte("a,b\n1,2\n3,4\n")))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	// upload auto-runs validation? No — the service.Upload does not validate;
	// the HTTP handler does. Validate explicitly here.
	if _, err := svc.Validate(ctx, d.ID); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	v, err := svc.CreateVersion(ctx, CreateVersionInput{DatasetID: d.ID})
	if err != nil {
		t.Fatalf("CreateVersion: %v", err)
	}
	if v.VersionNumber != 1 {
		t.Errorf("version number = %d, want 1", v.VersionNumber)
	}
	if v.StorageKey == "" || v.StorageKey == d.StorageKey {
		t.Errorf("version storage key should differ from staging: %q", v.StorageKey)
	}
	if _, ok := st.objects[v.StorageKey]; !ok {
		t.Error("version object not copied to storage")
	}
	if v.RowCount != 2 {
		t.Errorf("version row count = %d, want 2", v.RowCount)
	}
	if len(v.SchemaSnapshot) != 2 {
		t.Errorf("version schema cols = %d, want 2", len(v.SchemaSnapshot))
	}
}

func TestCreateVersionSequentialNumbers(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	vrepo := newFakeVersionRepo()
	svc := NewService(repo, st, 1<<20)
	svc.SetVersionRepository(vrepo)
	ws := uuid.New()
	d, _ := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "S"}, "s.csv", bytes.NewReader([]byte("a\n1\n")))
	_, _ = svc.Validate(ctx, d.ID)

	v1, err := svc.CreateVersion(ctx, CreateVersionInput{DatasetID: d.ID})
	if err != nil {
		t.Fatalf("v1: %v", err)
	}
	v2, err := svc.CreateVersion(ctx, CreateVersionInput{DatasetID: d.ID})
	if err != nil {
		t.Fatalf("v2: %v", err)
	}
	if v1.VersionNumber != 1 || v2.VersionNumber != 2 {
		t.Errorf("numbers = %d, %d, want 1, 2", v1.VersionNumber, v2.VersionNumber)
	}
}

func TestCreateVersionRequiresValidated(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	vrepo := newFakeVersionRepo()
	svc := NewService(repo, st, 1<<20)
	svc.SetVersionRepository(vrepo)
	ws := uuid.New()
	d, _ := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "U"}, "u.csv", bytes.NewReader([]byte("a\n1\n")))
	// not validated yet
	_, err := svc.CreateVersion(ctx, CreateVersionInput{DatasetID: d.ID})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for unvalidated dataset, got %v", err)
	}
}

func TestListVersions(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	vrepo := newFakeVersionRepo()
	svc := NewService(repo, st, 1<<20)
	svc.SetVersionRepository(vrepo)
	ws := uuid.New()
	d, _ := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "L"}, "l.csv", bytes.NewReader([]byte("a\n1\n")))
	_, _ = svc.Validate(ctx, d.ID)
	for i := 0; i < 3; i++ {
		if _, err := svc.CreateVersion(ctx, CreateVersionInput{DatasetID: d.ID}); err != nil {
			t.Fatalf("CreateVersion: %v", err)
		}
	}
	vs, total, err := svc.ListVersions(ctx, VersionListParams{DatasetID: d.ID, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if total != 3 || len(vs) != 3 {
		t.Fatalf("total=%d len=%d, want 3/3", total, len(vs))
	}
	// newest first
	if vs[0].VersionNumber != 3 {
		t.Errorf("first version number = %d, want 3 (newest first)", vs[0].VersionNumber)
	}
}

func TestGetVersionNotFound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	svc.SetVersionRepository(newFakeVersionRepo())
	_, err := svc.GetVersion(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}
