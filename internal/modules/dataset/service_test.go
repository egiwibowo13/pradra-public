package dataset

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeRepo struct {
	items    map[uuid.UUID]*Dataset
	byName   map[string]uuid.UUID // key workspaceID:lower(name)
	createOK bool
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{items: map[uuid.UUID]*Dataset{}, byName: map[string]uuid.UUID{}, createOK: true}
}

func key(ws uuid.UUID, name string) string { return ws.String() + ":" + name }

func (f *fakeRepo) Create(ctx context.Context, in UploadInput) (*Dataset, error) {
	if _, dup := f.byName[key(in.WorkspaceID, in.Name)]; dup {
		return nil, domerr.New(domerr.CodeConflict, "dataset name already exists in this workspace")
	}
	d := &Dataset{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, Name: in.Name,
		Description: in.Description, Source: in.Source, Status: StatusUploaded,
		StorageKey: in.StorageKey, Format: in.Format, SizeBytes: in.SizeBytes,
		Statistics: map[string]any{}, Validation: map[string]any{},
		Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(), CreatedBy: in.CreatedBy,
	}
	f.items[d.ID] = d
	f.byName[key(in.WorkspaceID, in.Name)] = d.ID
	return d, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Dataset, error) {
	d, ok := f.items[id]
	if !ok || d.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "dataset not found")
	}
	cp := *d
	return &cp, nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*Dataset, int, error) {
	var all []*Dataset
	for _, d := range f.items {
		if d.DeletedAt != nil || d.WorkspaceID != p.WorkspaceID {
			continue
		}
		if p.Status != "" && d.Status != p.Status {
			continue
		}
		cp := *d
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

func (f *fakeRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Dataset, error) {
	d, ok := f.items[id]
	if !ok || d.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "dataset not found")
	}
	d.Status = status
	cp := *d
	return &cp, nil
}

func (f *fakeRepo) UpdateProfile(ctx context.Context, id uuid.UUID, in ProfileUpdate) (*Dataset, error) {
	d, ok := f.items[id]
	if !ok || d.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "dataset not found")
	}
	d.Status = in.Status
	d.SchemaSnapshot = in.SchemaSnapshot
	d.Statistics = in.Statistics
	d.Validation = in.Validation
	d.RowCount = in.RowCount
	cp := *d
	return &cp, nil
}

func (f *fakeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	d, ok := f.items[id]
	if !ok || d.DeletedAt != nil {
		return domerr.New(domerr.CodeNotFound, "dataset not found")
	}
	now := time.Now()
	d.DeletedAt = &now
	d.Status = StatusDeprecated
	return nil
}

type fakeStorage struct {
	objects  map[string][]byte
	putCalls int
	getErr   error
}

func newFakeStorage() *fakeStorage {
	return &fakeStorage{objects: map[string][]byte{}}
}

func (s *fakeStorage) Put(ctx context.Context, key, ct string, r io.Reader) error {
	s.putCalls++
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.objects[key] = b
	return nil
}

func (s *fakeStorage) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	b, ok := s.objects[key]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "object not found")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (s *fakeStorage) Copy(ctx context.Context, srcKey, dstKey string) error {
	b, ok := s.objects[srcKey]
	if !ok {
		return domerr.New(domerr.CodeNotFound, "source object not found")
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	s.objects[dstKey] = cp
	return nil
}

func (s *fakeStorage) Delete(ctx context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

func TestUploadStagesAndCreates(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	svc := NewService(repo, st, 1<<20)
	ws := uuid.New()

	d, err := svc.Upload(ctx, UploadInput{
		WorkspaceID: ws, Name: "Telemetry", Source: SourceUpload, Format: "csv",
	}, "telemetry.csv", bytes.NewReader([]byte("a,b\n1,2\n")))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if d.Status != StatusUploaded {
		t.Errorf("status = %q, want uploaded", d.Status)
	}
	if d.StorageKey == "" {
		t.Error("storage_key empty")
	}
	if _, ok := st.objects[d.StorageKey]; !ok {
		t.Error("object not staged")
	}
}

func TestUploadValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	ws := uuid.New()
	// empty name
	if _, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "  "}, "x.csv", bytes.NewReader([]byte("a\n"))); err == nil {
		t.Fatal("expected error for empty name")
	}
	// missing workspace
	if _, err := svc.Upload(ctx, UploadInput{Name: "X"}, "x.csv", bytes.NewReader([]byte("a\n"))); err == nil {
		t.Fatal("expected error for missing workspace")
	}
	// invalid source
	if _, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "X", Source: "bogus"}, "x.csv", bytes.NewReader([]byte("a\n"))); err == nil {
		t.Fatal("expected error for invalid source")
	}
}

func TestUploadCleansUpOnDBFailure(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	ws := uuid.New()
	// seed a dataset to force a name conflict on the second upload
	_, _ = repo.Create(ctx, UploadInput{WorkspaceID: ws, Name: "Dup", StorageKey: "staging/x"})
	svc := NewService(repo, st, 1<<20)
	_, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "Dup"}, "dup.csv", bytes.NewReader([]byte("a\n")))
	if err == nil {
		t.Fatal("expected conflict error")
	}
	// staged object must be cleaned up
	for k := range st.objects {
		t.Errorf("staging should be empty after DB failure, found %s", k)
	}
}

func TestUploadWithoutStorageConfigured(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo(), nil, 1<<20)
	_, err := svc.Upload(ctx, UploadInput{WorkspaceID: uuid.New(), Name: "X"}, "x.csv", bytes.NewReader([]byte("a\n")))
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInternal {
		t.Fatalf("expected internal error for unconfigured storage, got %v", err)
	}
}

func TestDownloadStreaming(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	svc := NewService(repo, st, 1<<20)
	ws := uuid.New()
	content := "a,b\n1,2\n3,4\n"
	d, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "D"}, "d.csv", bytes.NewReader([]byte(content)))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	rc, got, err := svc.Download(ctx, d.ID)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	defer rc.Close()
	if got.ID != d.ID {
		t.Error("download returned wrong dataset")
	}
	b, _ := io.ReadAll(rc)
	if string(b) != content {
		t.Errorf("downloaded content mismatch: got %q", string(b))
	}
}

func TestDownloadNotFound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	_, _, err := svc.Download(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestListRequiresWorkspace(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	if _, _, err := svc.List(ctx, ListParams{Page: 1, PageSize: 10}); err == nil {
		t.Fatal("expected error when workspace missing")
	}
}

func TestListByWorkspace(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	svc := NewService(repo, st, 1<<20)
	wsA := uuid.New()
	wsB := uuid.New()
	for _, n := range []string{"a", "b"} {
		if _, err := svc.Upload(ctx, UploadInput{WorkspaceID: wsA, Name: n}, n+".csv", bytes.NewReader([]byte("x\n"))); err != nil {
			t.Fatalf("Upload: %v", err)
		}
	}
	if _, err := svc.Upload(ctx, UploadInput{WorkspaceID: wsB, Name: "c"}, "c.csv", bytes.NewReader([]byte("x\n"))); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	ds, total, err := svc.List(ctx, ListParams{WorkspaceID: wsA, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(ds) != 2 {
		t.Errorf("total=%d len=%d, want 2/2", total, len(ds))
	}
}

func TestValidatePopulatesStatsAndStatus(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	svc := NewService(repo, st, 1<<20)
	ws := uuid.New()
	d, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "V"}, "v.csv",
		bytes.NewReader([]byte("a,b\n1,2\n3,4\n")))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	v, err := svc.Validate(ctx, d.ID)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if v.Status != StatusValidated {
		t.Errorf("status = %q, want validated", v.Status)
	}
	if v.RowCount != 2 {
		t.Errorf("row count = %d, want 2", v.RowCount)
	}
	if len(v.SchemaSnapshot) != 2 {
		t.Errorf("schema cols = %d, want 2", len(v.SchemaSnapshot))
	}
	if v.Statistics == nil || len(v.Statistics) == 0 {
		t.Error("statistics not populated")
	}
	if v.Validation == nil {
		t.Error("validation not populated")
	}
}

func TestValidateFailedDataset(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	svc := NewService(repo, st, 1<<20)
	ws := uuid.New()
	// duplicate columns -> validation fails
	d, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "F"}, "f.csv",
		bytes.NewReader([]byte("a,a\n1,2\n")))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	v, err := svc.Validate(ctx, d.ID)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if v.Status != StatusFailed {
		t.Errorf("status = %q, want failed", v.Status)
	}
}

func TestGetStatsBeforeValidation(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	st := newFakeStorage()
	svc := NewService(repo, st, 1<<20)
	ws := uuid.New()
	d, err := svc.Upload(ctx, UploadInput{WorkspaceID: ws, Name: "S"}, "s.csv",
		bytes.NewReader([]byte("a\n1\n")))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	// fakeRepo.Upload doesn't auto-validate; mimic by querying before Validate.
	_, err = svc.GetStats(ctx, d.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input before validation, got %v", err)
	}
}
