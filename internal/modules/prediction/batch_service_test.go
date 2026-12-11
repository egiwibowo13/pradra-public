package prediction

import (
	"bytes"
	"context"
	"encoding/csv"
	stderrors "errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// memStore is an in-memory ObjectStore.
type memStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	putErr  error
	getErr  error
}

func newMemStore() *memStore { return &memStore{objects: map[string][]byte{}} }

func (m *memStore) Put(ctx context.Context, key, contentType string, r io.Reader) error {
	if m.putErr != nil {
		return m.putErr
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.objects[key] = b
	m.mu.Unlock()
	return nil
}

func (m *memStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	m.mu.Lock()
	b, ok := m.objects[key]
	m.mu.Unlock()
	if !ok {
		return nil, stderrors.New("no such key: " + key)
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memStore) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return "https://storage.example/" + key + "?ttl=" + ttl.String(), nil
}

func (m *memStore) object(key string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.objects[key]
}

// memBatchRepo is an in-memory BatchRepository.
type memBatchRepo struct {
	mu   sync.Mutex
	jobs map[uuid.UUID]*BatchJob
}

func newMemBatchRepo() *memBatchRepo { return &memBatchRepo{jobs: map[uuid.UUID]*BatchJob{}} }

func (m *memBatchRepo) Create(ctx context.Context, in createBatchJob) (*BatchJob, error) {
	j := &BatchJob{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, CapabilityID: in.CapabilityID,
		DeploymentID: in.DeploymentID, ArtifactRef: in.ArtifactRef,
		InputSchema: in.InputSchema, OutputSchema: in.OutputSchema,
		Status: BatchQueued, InputKey: in.InputKey, InputFormat: in.InputFormat,
		ReferenceTime: in.ReferenceTime, TotalRows: in.TotalRows, CreatedBy: in.CreatedBy,
	}
	m.mu.Lock()
	m.jobs[j.ID] = j
	m.mu.Unlock()
	return m.copyOf(j.ID)
}

func (m *memBatchRepo) copyOf(id uuid.UUID) (*BatchJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "batch prediction job not found")
	}
	c := *j
	return &c, nil
}

func (m *memBatchRepo) GetByID(ctx context.Context, id uuid.UUID) (*BatchJob, error) {
	return m.copyOf(id)
}

func (m *memBatchRepo) List(ctx context.Context, p BatchListParams) ([]*BatchJob, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*BatchJob
	for _, j := range m.jobs {
		if j.WorkspaceID == p.WorkspaceID {
			c := *j
			out = append(out, &c)
		}
	}
	return out, len(out), nil
}

func (m *memBatchRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status BatchStatus) (*BatchJob, error) {
	m.mu.Lock()
	if j, ok := m.jobs[id]; ok {
		j.Status = status
	}
	m.mu.Unlock()
	return m.copyOf(id)
}

func (m *memBatchRepo) UpdateProgress(ctx context.Context, id uuid.UUID, processed, failed int) error {
	m.mu.Lock()
	if j, ok := m.jobs[id]; ok {
		j.ProcessedRows, j.FailedRows = processed, failed
	}
	m.mu.Unlock()
	return nil
}

func (m *memBatchRepo) Finish(ctx context.Context, id uuid.UUID, status BatchStatus, total, processed, failed int, outputKey, jobErr string) (*BatchJob, error) {
	m.mu.Lock()
	if j, ok := m.jobs[id]; ok {
		j.Status, j.TotalRows, j.ProcessedRows, j.FailedRows = status, total, processed, failed
		j.OutputKey, j.Error = outputKey, jobErr
	}
	m.mu.Unlock()
	return m.copyOf(id)
}

// setStatus forces a status change out of band, simulating a concurrent cancel.
func (m *memBatchRepo) setStatus(id uuid.UUID, status BatchStatus) {
	m.mu.Lock()
	m.jobs[id].Status = status
	m.mu.Unlock()
}

// stubBatchPredictor echoes a fixed prediction per row and records what it saw.
// onChunk, when set, runs after each chunk is scored so a test can mutate job
// state mid-run.
type stubBatchPredictor struct {
	mu             sync.Mutex
	chunks         int
	rowsSeen       []map[string]any
	referenceTimes []time.Time
	err            error
	onChunk        func(n int)
}

func (p *stubBatchPredictor) PredictBatch(ctx context.Context, artifactKey string, rows []map[string]any, refTime time.Time) ([]BatchRowResult, error) {
	p.mu.Lock()
	if p.err != nil {
		p.mu.Unlock()
		return nil, p.err
	}
	p.chunks++
	n := p.chunks
	p.referenceTimes = append(p.referenceTimes, refTime)
	out := make([]BatchRowResult, len(rows))
	for i, r := range rows {
		p.rowsSeen = append(p.rowsSeen, r)
		out[i] = BatchRowResult{Prediction: 1.0, Probabilities: map[string]float64{"yes": 0.75}}
	}
	hook := p.onChunk
	p.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	return out, nil
}

func (p *stubBatchPredictor) chunkCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.chunks
}

// newBatchSvc builds a BatchService over in-memory fakes with one live route.
func newBatchSvc(t *testing.T, pred BatchPredictor) (*BatchService, *memBatchRepo, *memStore, uuid.UUID) {
	t.Helper()
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: contractCap()})
	capID := uuid.New()
	if err := svc.Register(context.Background(), capID, uuid.New(),
		"/api/v1/predict/"+capID.String(), "models/x/y.bin"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	repo, store := newMemBatchRepo(), newMemStore()
	batch := NewBatchService(repo, svc.BatchRegistry(), nil, "batch-predictions")
	batch.SetStore(store)
	if pred != nil {
		batch.SetBatchPredictor(pred)
	}
	return batch, repo, store, capID
}

func submitInline(t *testing.T, svc *BatchService, capID uuid.UUID, rows []map[string]any) *BatchJob {
	t.Helper()
	job, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: uuid.New(), CapabilityID: capID, Inputs: rows,
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return job
}

// readResults parses a job's result file into header + records.
func readResults(t *testing.T, store *memStore, job *BatchJob) ([]string, [][]string) {
	t.Helper()
	raw := store.object(job.OutputKey)
	if len(raw) == 0 {
		t.Fatalf("no result file at %q", job.OutputKey)
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("result file is not valid CSV: %v", err)
	}
	if len(records) == 0 {
		t.Fatal("result file has no header")
	}
	return records[0], records[1:]
}

func TestBatchSubmit_QueuesJobAndStagesInlineInputs(t *testing.T) {
	svc, _, store, capID := newBatchSvc(t, &stubBatchPredictor{})

	job := submitInline(t, svc, capID, []map[string]any{{"age": 30.0}, {"age": 40.0}})

	if job.Status != BatchQueued {
		t.Fatalf("status = %q, want queued", job.Status)
	}
	if job.TotalRows != 2 {
		t.Fatalf("total_rows = %d, want 2", job.TotalRows)
	}
	if job.InputFormat != FormatJSONL {
		t.Fatalf("input_format = %q, want jsonl", job.InputFormat)
	}
	if len(store.object(job.InputKey)) == 0 {
		t.Fatalf("inline inputs were not staged at %q", job.InputKey)
	}
	if job.ArtifactRef != "models/x/y.bin" {
		t.Fatalf("artifact_ref = %q, want the live route's artifact", job.ArtifactRef)
	}
}

func TestBatchSubmit_RejectsBothOrNeitherSource(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	ws := uuid.New()

	for _, tc := range []struct {
		name string
		in   SubmitBatchInput
	}{
		{"neither", SubmitBatchInput{WorkspaceID: ws, CapabilityID: capID}},
		{"both", SubmitBatchInput{WorkspaceID: ws, CapabilityID: capID,
			Inputs:   []map[string]any{{"age": 1.0}},
			InputKey: uploadPrefix(ws) + "in.csv"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Submit(context.Background(), tc.in)
			if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
				t.Fatalf("err = %v, want invalid_input", err)
			}
		})
	}
}

// A batch job reads whatever key it carries out of the shared bucket, and the
// result file echoes each row's source columns back to the caller. A key
// outside the caller's own upload prefix would therefore read out another
// tenant's data.
func TestBatchSubmit_RejectsInputKeyOutsideWorkspacePrefix(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	ws, victim := uuid.New(), uuid.New()

	for _, key := range []string{
		"versions/other-workspace/v1/data.csv",                           // another tenant's dataset version
		uploadPrefix(victim) + "secrets.csv",                             // another workspace's uploads
		uploadPrefix(ws) + "../../" + victim.String() + "/uploads/x.csv", // traversal out of the prefix
		"/etc/passwd.csv",                 // absolute
		"./" + uploadPrefix(ws) + "x.csv", // unnormalized
		uploadPrefix(ws),                  // the prefix itself, no object
		"",                                // empty
	} {
		t.Run(key, func(t *testing.T) {
			_, err := svc.Submit(context.Background(), SubmitBatchInput{
				WorkspaceID: ws, CapabilityID: capID, InputKey: key,
			})
			if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
				t.Fatalf("key %q was accepted (err = %v), want invalid_input", key, err)
			}
		})
	}
}

func TestBatchStageInput_GeneratesKeyUnderWorkspacePrefix(t *testing.T) {
	svc, _, store, _ := newBatchSvc(t, &stubBatchPredictor{})
	ws := uuid.New()

	// The caller's filename picks the format but never the key: a filename of
	// "../../escape.csv" must not place the object outside the prefix.
	key, format, err := svc.StageInput(context.Background(), ws, "../../escape.csv",
		strings.NewReader("age\n30\n"))
	if err != nil {
		t.Fatalf("StageInput: %v", err)
	}
	if format != FormatCSV {
		t.Fatalf("format = %q, want csv", format)
	}
	if !strings.HasPrefix(key, uploadPrefix(ws)) {
		t.Fatalf("key %q escaped the workspace upload prefix", key)
	}
	if strings.Contains(key, "..") || strings.Contains(key, "escape") {
		t.Fatalf("key %q reused the caller's filename", key)
	}
	if len(store.object(key)) == 0 {
		t.Fatalf("nothing was written at %q", key)
	}
	// The key it generated must be one Submit accepts.
	if _, err := validateInputKey(ws, key); err != nil {
		t.Fatalf("StageInput produced a key Submit rejects: %v", err)
	}
}

func TestBatchStageInput_RejectsUnsupportedExtension(t *testing.T) {
	svc, _, _, _ := newBatchSvc(t, &stubBatchPredictor{})

	_, _, err := svc.StageInput(context.Background(), uuid.New(), "scores.parquet",
		strings.NewReader("x"))
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("err = %v, want invalid_input", err)
	}
}

func TestBatchSubmit_UndeployedCapability404(t *testing.T) {
	svc, _, _, _ := newBatchSvc(t, &stubBatchPredictor{})

	_, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: uuid.New(), CapabilityID: uuid.New(), Inputs: []map[string]any{{"age": 1.0}},
	})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}
}

func TestBatchSubmit_NoPredictorUnavailable(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, nil)

	_, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: uuid.New(), CapabilityID: capID, Inputs: []map[string]any{{"age": 1.0}},
	})
	if !stderrors.Is(err, ErrPredictorUnavailable) {
		t.Fatalf("err = %v, want ErrPredictorUnavailable", err)
	}
}

func TestBatchSubmit_RejectsUnsupportedInputKeyExtension(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	ws := uuid.New()

	_, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: ws, CapabilityID: capID, InputKey: uploadPrefix(ws) + "scores.parquet",
	})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("err = %v, want invalid_input", err)
	}
}

// stageCSV puts a CSV where an upload would have, and returns its key.
func stageCSV(t *testing.T, svc *BatchService, ws uuid.UUID, body string) string {
	t.Helper()
	key, _, err := svc.StageInput(context.Background(), ws, "scores.csv", strings.NewReader(body))
	if err != nil {
		t.Fatalf("StageInput: %v", err)
	}
	return key
}

func TestBatchProcess_InlineJSONLWritesResults(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, repo, store, capID := newBatchSvc(t, pred)
	job := submitInline(t, svc, capID, []map[string]any{
		{"age": 30.0, "label": "a"},
		{"age": 40.0, "label": "b"},
	})

	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}

	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.Status != BatchSucceeded {
		t.Fatalf("status = %q (%s), want succeeded", done.Status, done.Error)
	}
	if done.ProcessedRows != 2 || done.FailedRows != 0 {
		t.Fatalf("processed=%d failed=%d, want 2/0", done.ProcessedRows, done.FailedRows)
	}

	header, rows := readResults(t, store, done)
	// Source columns (sorted, for JSONL) then prediction, probabilities, error.
	want := []string{"age", "label", "score", "probabilities", "error"}
	if strings.Join(header, ",") != strings.Join(want, ",") {
		t.Fatalf("header = %v, want %v", header, want)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d result rows, want 2", len(rows))
	}
	if rows[0][0] != "30" || rows[0][1] != "a" {
		t.Fatalf("source columns not echoed: %v", rows[0])
	}
	if rows[0][2] != "1" {
		t.Fatalf("prediction = %q, want 1", rows[0][2])
	}
	if rows[0][3] != `{"yes":0.75}` {
		t.Fatalf("probabilities = %q", rows[0][3])
	}
	if rows[0][4] != "" {
		t.Fatalf("error column = %q, want empty", rows[0][4])
	}
}

func TestBatchProcess_ReferenceTimeIsFrozenAcrossChunks(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, _, _, capID := newBatchSvc(t, pred)
	svc.chunkSize = 1 // force one chunk per row

	job := submitInline(t, svc, capID, []map[string]any{{"age": 1.0}, {"age": 2.0}, {"age": 3.0}})
	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}

	if pred.chunks != 3 {
		t.Fatalf("chunks = %d, want 3", pred.chunks)
	}
	// Every chunk must carry the same frozen instant: a derived feature like
	// days_since(...) must not drift between the first and last row of a job.
	for i, rt := range pred.referenceTimes {
		if !rt.Equal(job.ReferenceTime) {
			t.Fatalf("chunk %d reference_time = %s, want %s", i, rt, job.ReferenceTime)
		}
	}
}

func TestBatchProcess_InvalidRowIsIsolatedNotFatal(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, repo, store, capID := newBatchSvc(t, pred)
	// The contract requires `age`; the middle row omits it.
	job := submitInline(t, svc, capID, []map[string]any{
		{"age": 30.0}, {"label": "no-age"}, {"age": 50.0},
	})

	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}

	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.Status != BatchSucceeded {
		t.Fatalf("status = %q, want succeeded despite one bad row", done.Status)
	}
	if done.FailedRows != 1 || done.ProcessedRows != 3 {
		t.Fatalf("processed=%d failed=%d, want 3/1", done.ProcessedRows, done.FailedRows)
	}
	// The bad row never reached the runtime.
	if len(pred.rowsSeen) != 2 {
		t.Fatalf("runtime saw %d rows, want 2", len(pred.rowsSeen))
	}

	_, rows := readResults(t, store, done)
	if len(rows) != 3 {
		t.Fatalf("got %d result rows, want 3 (one per input)", len(rows))
	}
	errCol := len(rows[1]) - 1
	if !strings.Contains(rows[1][errCol], "inputs.age") {
		t.Fatalf("row 2 error = %q, want it to name the missing field", rows[1][errCol])
	}
	if rows[0][errCol] != "" || rows[2][errCol] != "" {
		t.Fatalf("a valid row carried an error: %v / %v", rows[0], rows[2])
	}
}

func TestBatchProcess_AllRowsInvalidFailsJob(t *testing.T) {
	svc, repo, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	job := submitInline(t, svc, capID, []map[string]any{{"label": "x"}, {"label": "y"}})

	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}

	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.Status != BatchFailed {
		t.Fatalf("status = %q, want failed when every row failed", done.Status)
	}
	if !strings.Contains(done.Error, "all 2 rows failed") {
		t.Fatalf("error = %q, want it to say every row failed", done.Error)
	}
	// The result file is still written so the caller can see why.
	if !done.HasOutput() {
		t.Fatal("failed-every-row job wrote no result file")
	}
}

func TestBatchProcess_RuntimeErrorFailsJob(t *testing.T) {
	pred := &stubBatchPredictor{err: domerr.New(domerr.CodeInternal, "runtime exploded")}
	svc, repo, _, capID := newBatchSvc(t, pred)
	job := submitInline(t, svc, capID, []map[string]any{{"age": 1.0}})

	if err := svc.Process(context.Background(), job.ID); err == nil {
		t.Fatal("Process succeeded, want the runtime error surfaced")
	}
	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.Status != BatchFailed {
		t.Fatalf("status = %q, want failed", done.Status)
	}
	if done.HasOutput() {
		t.Fatalf("a failed job published a result file at %q", done.OutputKey)
	}
}

func TestBatchProcess_CancelBetweenChunksStopsWithoutOutput(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, repo, _, capID := newBatchSvc(t, pred)
	svc.chunkSize = 1 // one chunk per row, so there is a "between chunks" to hit

	job := submitInline(t, svc, capID, []map[string]any{{"age": 1.0}, {"age": 2.0}, {"age": 3.0}})
	// Cancel once the job is already running and has scored its first chunk.
	// Process re-reads the status before each chunk and must stop there.
	pred.onChunk = func(n int) {
		if n == 1 {
			repo.setStatus(job.ID, BatchCancelled)
		}
	}

	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if got := pred.chunkCount(); got != 1 {
		t.Fatalf("scored %d chunks, want 1 — the cancel was not observed", got)
	}
	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.Status != BatchCancelled {
		t.Fatalf("status = %q, want cancelled to survive Process", done.Status)
	}
	if done.HasOutput() {
		t.Fatal("a cancelled job wrote a result file")
	}
}

func TestBatchProcess_SkipsNonQueuedJob(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, repo, _, capID := newBatchSvc(t, pred)
	job := submitInline(t, svc, capID, []map[string]any{{"age": 1.0}})
	repo.setStatus(job.ID, BatchSucceeded) // simulate a duplicate queue delivery

	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if got := pred.chunkCount(); got != 0 {
		t.Fatalf("a duplicate delivery re-ran the job (%d chunks)", got)
	}
}

func TestBatchProcess_CSVInputIsTypedFromContract(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, repo, store, capID := newBatchSvc(t, pred)

	ws := uuid.New()
	key := stageCSV(t, svc, ws, "age,label\n30,a\n40,b\n")
	job, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: ws, CapabilityID: capID, InputKey: key,
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if job.InputFormat != FormatCSV {
		t.Fatalf("input_format = %q, want csv", job.InputFormat)
	}

	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.Status != BatchSucceeded {
		t.Fatalf("status = %q (%s), want succeeded", done.Status, done.Error)
	}
	// A file input's row count is unknown at submit and filled in at finish.
	if done.TotalRows != 2 {
		t.Fatalf("total_rows = %d, want 2", done.TotalRows)
	}
	// `age` is declared `number`, so the CSV text must reach the runtime as a
	// float — the contract validator rejects a string there.
	if got, ok := pred.rowsSeen[0]["age"].(float64); !ok || got != 30 {
		t.Fatalf("age reached runtime as %#v, want float64(30)", pred.rowsSeen[0]["age"])
	}

	header, _ := readResults(t, store, done)
	// CSV source column order is preserved from the file's own header.
	if strings.Join(header, ",") != "age,label,score,probabilities,error" {
		t.Fatalf("header = %v", header)
	}
}

func TestBatchProcess_CSVUnparseableCellIsRowError(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, repo, store, capID := newBatchSvc(t, pred)

	ws := uuid.New()
	key := stageCSV(t, svc, ws, "age,label\nthirty,a\n40,b\n")
	job, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: ws, CapabilityID: capID, InputKey: key,
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}

	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.FailedRows != 1 || done.ProcessedRows != 2 {
		t.Fatalf("processed=%d failed=%d, want 2/1", done.ProcessedRows, done.FailedRows)
	}
	_, rows := readResults(t, store, done)
	errCol := len(rows[0]) - 1
	if !strings.Contains(rows[0][errCol], "is not a number") {
		t.Fatalf("row 1 error = %q", rows[0][errCol])
	}
}

func TestBatchDownloadURL_RequiresFinishedJob(t *testing.T) {
	svc, repo, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	job := submitInline(t, svc, capID, []map[string]any{{"age": 1.0}})

	if _, err := svc.DownloadURL(context.Background(), job.ID); err == nil {
		t.Fatal("queued job yielded a download link")
	}

	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	link, err := svc.DownloadURL(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("DownloadURL: %v", err)
	}
	done, _ := repo.GetByID(context.Background(), job.ID)
	if !strings.Contains(link.URL, done.OutputKey) {
		t.Fatalf("url = %q, want it to point at %q", link.URL, done.OutputKey)
	}
	if !link.ExpiresAt.After(time.Now()) {
		t.Fatalf("expires_at = %s, want future", link.ExpiresAt)
	}
}

func TestBatchCancel_RejectsTerminalJob(t *testing.T) {
	svc, repo, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	job := submitInline(t, svc, capID, []map[string]any{{"age": 1.0}})
	repo.setStatus(job.ID, BatchSucceeded)

	_, err := svc.Cancel(context.Background(), job.ID)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("err = %v, want invalid_input", err)
	}
}

func TestResolvePredictionColumn_AvoidsSourceCollision(t *testing.T) {
	schema := map[string]any{"outputs": []any{map[string]any{"name": "score"}}}

	if got := resolvePredictionColumn(schema, []string{"age"}); got != "score" {
		t.Fatalf("got %q, want score", got)
	}
	// A source column already named `score` would otherwise be overwritten.
	if got := resolvePredictionColumn(schema, []string{"age", "score"}); got != "score_prediction" {
		t.Fatalf("got %q, want score_prediction", got)
	}
}
