package prediction

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/queue"
)

// ObjectStore is the slice of the storage client the batch module needs.
// Declared here rather than imported so tests can substitute an in-memory
// store, per the module-boundary convention.
type ObjectStore interface {
	Put(ctx context.Context, key, contentType string, r io.Reader) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

const (
	// maxInlineRows bounds `inputs` supplied directly in the submit body. A
	// larger job must be uploaded to object storage first: an HTTP request body
	// is not a batch input channel.
	maxInlineRows = 10_000

	// batchChunkSize is how many rows are scored per runtime call. One call per
	// row would make a million-row job a million round trips; one call per job
	// would make the runtime hold the whole input in memory.
	batchChunkSize = 1_000

	// outputContentType is the media type of the result file.
	outputContentType = "text/csv"

	// defaultMaxInputBytes bounds an uploaded batch input when no limit is
	// configured. Overridden from AIFORGE_BATCH_INPUT_MAX_MB.
	defaultMaxInputBytes = 1 << 30 // 1 GiB

	// errorColumn and probabilitiesColumn are appended to every result file.
	errorColumn         = "error"
	probabilitiesColumn = "probabilities"
)

// BatchService owns asynchronous batch prediction jobs (P-081): accepting a
// submission, scoring it off the request path, and writing the results to
// object storage.
//
// It shares the queue infrastructure with training (P-040) but subscribes to
// its own subject, so a backlog of batch work cannot starve the training
// worker — and, more importantly, batch throughput and real-time latency stay
// on separate capacity (docs/15).
type BatchService struct {
	repo          BatchRepository
	store         ObjectStore
	queue         queue.Queue
	predictor     BatchPredictor
	reg           *registry
	subject       string
	chunkSize     int
	maxInputBytes int64
}

// NewBatchService builds a BatchService. store and predictor may be nil, in
// which case Submit rejects cleanly rather than accepting a job that can never
// run. queue may be nil (jobs are recorded but never dispatched).
func NewBatchService(repo BatchRepository, reg *registry, q queue.Queue, subject string) *BatchService {
	if subject == "" {
		subject = "batch-predictions"
	}
	return &BatchService{
		repo: repo, reg: reg, queue: q, subject: subject,
		chunkSize:     batchChunkSize,
		maxInputBytes: defaultMaxInputBytes,
	}
}

// SetStore wires object storage for staging inputs and writing results.
func (s *BatchService) SetStore(o ObjectStore) { s.store = o }

// SetMaxInputBytes bounds an uploaded batch input. Values below 1 are ignored.
func (s *BatchService) SetMaxInputBytes(n int64) {
	if n > 0 {
		s.maxInputBytes = n
	}
}

// MaxInputBytes is the upload size ceiling enforced by the submit handler.
func (s *BatchService) MaxInputBytes() int64 { return s.maxInputBytes }

// SetBatchPredictor wires the runtime that scores chunks.
func (s *BatchService) SetBatchPredictor(p BatchPredictor) { s.predictor = p }

// BatchRegistry exposes the live route registry to the batch service. The
// prediction Service and BatchService share one registry so a batch job is
// scored by exactly the deployment the real-time endpoint would have used.
func (s *Service) BatchRegistry() *registry { return s.reg }

// Submit validates the request, snapshots the serving deployment, stages the
// input in object storage, and enqueues the job. It returns the queued job
// without waiting for it to run (202 + status_url, per docs/22).
func (s *BatchService) Submit(ctx context.Context, in SubmitBatchInput) (*BatchJob, error) {
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if in.CapabilityID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability_id is required")
	}
	hasInline, hasKey := len(in.Inputs) > 0, strings.TrimSpace(in.InputKey) != ""
	if hasInline == hasKey {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"exactly one of inputs or input_key must be provided")
	}
	if len(in.Inputs) > maxInlineRows {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("inputs holds %d rows; at most %d may be sent inline — upload larger inputs and pass input_key",
				len(in.Inputs), maxInlineRows))
	}
	if s.store == nil {
		return nil, domerr.New(domerr.CodeInternal, "object storage is not configured; batch prediction is unavailable")
	}
	if s.predictor == nil {
		return nil, ErrPredictorUnavailable
	}

	// Resolve the live route now and snapshot it. Scoring against whatever is
	// deployed when each chunk happens to run would let one result file mix two
	// model versions.
	route, ok := s.reg.lookup(in.CapabilityID)
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "no active deployment for this capability")
	}

	referenceTime := time.Now().UTC()

	inputKey, format, total, err := s.resolveInput(ctx, in)
	if err != nil {
		return nil, err
	}

	job, err := s.repo.Create(ctx, createBatchJob{
		WorkspaceID:   in.WorkspaceID,
		CapabilityID:  in.CapabilityID,
		DeploymentID:  route.DeploymentID,
		ArtifactRef:   route.ArtifactRef,
		InputSchema:   route.InputSchema,
		OutputSchema:  route.OutputSchema,
		InputKey:      inputKey,
		InputFormat:   format,
		ReferenceTime: referenceTime,
		TotalRows:     total,
		CreatedBy:     in.CreatedBy,
	})
	if err != nil {
		return nil, err
	}
	if err := s.publish(ctx, job.ID); err != nil {
		// The job is durably queued; a dropped in-memory message only delays it.
		// Surface the publish failure rather than rolling the job back.
		return job, fmt.Errorf("batch prediction: publish job: %w", err)
	}
	return job, nil
}

// uploadPrefix is the only location a caller-supplied input_key may point at:
// objects this platform itself wrote, for this workspace.
func uploadPrefix(workspaceID uuid.UUID) string {
	return fmt.Sprintf("batch-predictions/%s/uploads/", workspaceID)
}

// formatForExt maps an object key or filename's extension to an input format.
func formatForExt(name string) (string, error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".csv":
		return FormatCSV, nil
	case ".jsonl", ".ndjson":
		return FormatJSONL, nil
	default:
		return "", domerr.New(domerr.CodeInvalidInput, "input must be a .csv or .jsonl file")
	}
}

// validateInputKey confines a caller-supplied key to the workspace's own upload
// prefix and returns its format.
//
// The bucket is shared across every tenant, and the worker reads whatever key
// the job carries. Without this check an authenticated caller could submit a
// batch against another workspace's dataset version — and because the result
// file echoes each row's source columns back to the caller, the job would read
// out the contents of that object. Extension alone is no defence: every dataset
// version on this platform is a .csv.
//
// Objects under the upload prefix are only ever created by StageInput, which
// names them itself, so a caller cannot forge a key into another tenant's data.
func validateInputKey(workspaceID uuid.UUID, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", domerr.New(domerr.CodeInvalidInput, "input_key is required")
	}
	if strings.ContainsRune(key, 0) {
		return "", domerr.New(domerr.CodeInvalidInput, "input_key contains an invalid character")
	}
	// Reject anything not already normalized: "a/../b", "//a", "./a" and a
	// trailing slash all differ from their cleaned form. This runs before the
	// prefix check so "batch-predictions/{ws}/uploads/../../other/x.csv" cannot
	// pass the prefix test and then escape it.
	if path.Clean(key) != key || strings.HasPrefix(key, "/") {
		return "", domerr.New(domerr.CodeInvalidInput,
			"input_key must be a normalized, relative object key")
	}
	prefix := uploadPrefix(workspaceID)
	if !strings.HasPrefix(key, prefix) {
		return "", domerr.New(domerr.CodeInvalidInput,
			"input_key must name an object uploaded to this workspace, under "+prefix)
	}
	return formatForExt(key)
}

// StageInput streams an uploaded batch input into this workspace's upload
// prefix and returns the object key. The key is generated here, never taken
// from the caller: the filename only decides the format.
func (s *BatchService) StageInput(ctx context.Context, workspaceID uuid.UUID, filename string, r io.Reader) (key, format string, err error) {
	if s.store == nil {
		return "", "", domerr.New(domerr.CodeInternal,
			"object storage is not configured; batch prediction is unavailable")
	}
	format, err = formatForExt(filename)
	if err != nil {
		return "", "", err
	}
	contentType := "text/csv"
	if format == FormatJSONL {
		contentType = "application/x-ndjson"
	}
	key = uploadPrefix(workspaceID) + uuid.New().String() + strings.ToLower(path.Ext(filename))
	if err := s.store.Put(ctx, key, contentType, r); err != nil {
		return "", "", fmt.Errorf("batch prediction: stage upload: %w", err)
	}
	return key, format, nil
}

// resolveInput stages inline rows as JSONL, or validates a caller-supplied
// object key, and returns the key, its format, and the row count when known.
// A file input's row count is not known until it has been read, so it is
// reported as 0 until the job finishes.
func (s *BatchService) resolveInput(ctx context.Context, in SubmitBatchInput) (key, format string, total int, err error) {
	if len(in.Inputs) > 0 {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		for i, row := range in.Inputs {
			if err := enc.Encode(row); err != nil {
				return "", "", 0, domerr.New(domerr.CodeInvalidInput,
					fmt.Sprintf("inputs[%d] is not encodable as JSON", i))
			}
		}
		key = fmt.Sprintf("batch-predictions/%s/inputs/%s.jsonl", in.WorkspaceID, uuid.New())
		if err := s.store.Put(ctx, key, "application/x-ndjson", bytes.NewReader(buf.Bytes())); err != nil {
			return "", "", 0, fmt.Errorf("batch prediction: stage inputs: %w", err)
		}
		return key, FormatJSONL, len(in.Inputs), nil
	}

	// Re-validated here even when the handler just staged the upload itself:
	// Submit is a public entry point, and this is the check that keeps one
	// tenant's job from reading another tenant's objects.
	format, err = validateInputKey(in.WorkspaceID, in.InputKey)
	if err != nil {
		return "", "", 0, err
	}
	return strings.TrimSpace(in.InputKey), format, 0, nil
}

func (s *BatchService) publish(ctx context.Context, id uuid.UUID) error {
	if s.queue == nil {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"job_id": id.String()})
	return s.queue.Publish(ctx, s.subject, queue.Message{ID: id.String(), Body: payload})
}

// Get returns the job with the given id.
func (s *BatchService) Get(ctx context.Context, id uuid.UUID) (*BatchJob, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of batch jobs within a workspace.
func (s *BatchService) List(ctx context.Context, p BatchListParams) ([]*BatchJob, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.List(ctx, p)
}

// Cancel stops a queued or running job. A running worker observes the status
// change between chunks and stops without writing a result file.
func (s *BatchService) Cancel(ctx context.Context, id uuid.UUID) (*BatchJob, error) {
	j, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !j.Status.CanTransitionTo(BatchCancelled) {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("cannot cancel a %s job", j.Status))
	}
	return s.repo.UpdateStatus(ctx, id, BatchCancelled)
}

// DownloadURL returns a time-limited link to a finished job's result file.
func (s *BatchService) DownloadURL(ctx context.Context, id uuid.UUID) (*DownloadLink, error) {
	j, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !j.HasOutput() {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("job is %s and has no result file to download", j.Status))
	}
	if s.store == nil {
		return nil, domerr.New(domerr.CodeInternal, "object storage is not configured")
	}
	url, err := s.store.PresignGet(ctx, j.OutputKey, batchDownloadTTL)
	if err != nil {
		return nil, fmt.Errorf("batch prediction: presign result: %w", err)
	}
	return &DownloadLink{URL: url, ExpiresAt: time.Now().UTC().Add(batchDownloadTTL)}, nil
}

// StartBatchWorker subscribes the service's worker to the queue. The returned
// function unsubscribes.
func (s *BatchService) StartBatchWorker() (func() error, error) {
	if s.queue == nil {
		return func() error { return nil }, nil
	}
	return s.queue.Subscribe(s.subject, s.handle)
}

func (s *BatchService) handle(ctx context.Context, m queue.Message) error {
	id, err := uuid.Parse(m.ID)
	if err != nil {
		return err
	}
	return s.Process(ctx, id)
}

// Process runs one batch job to completion. It is exported so a worker, a test,
// or a future scheduled trigger can drive a job directly.
func (s *BatchService) Process(ctx context.Context, id uuid.UUID) error {
	job, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if job.Status != BatchQueued {
		// Cancelled before it started, or a duplicate queue delivery.
		return nil
	}
	if _, err := s.repo.UpdateStatus(ctx, id, BatchRunning); err != nil {
		return err
	}

	out, stats, err := s.score(ctx, job)
	if err != nil {
		if _, ferr := s.repo.Finish(ctx, id, BatchFailed, stats.total, stats.processed, stats.failed, "", err.Error()); ferr != nil {
			return fmt.Errorf("batch prediction: record failure (%v): %w", err, ferr)
		}
		return err
	}
	if stats.cancelled {
		// Cancel already moved the row to `cancelled`; do not overwrite it with a
		// terminal status the user did not ask for.
		return nil
	}

	outputKey := fmt.Sprintf("batch-predictions/%s/%s/results.csv", job.WorkspaceID, job.ID)
	if err := s.store.Put(ctx, outputKey, outputContentType, bytes.NewReader(out)); err != nil {
		wrapped := fmt.Errorf("batch prediction: write results: %w", err)
		_, _ = s.repo.Finish(ctx, id, BatchFailed, stats.total, stats.processed, stats.failed, "", wrapped.Error())
		return wrapped
	}

	// A job whose every row failed validation has produced a result file of
	// nothing but errors. Reporting that as "succeeded" would let a caller
	// download a file of failures and never notice.
	status, jobErr := BatchSucceeded, ""
	if stats.total > 0 && stats.failed == stats.total {
		status = BatchFailed
		jobErr = fmt.Sprintf("all %d rows failed; see the result file for per-row errors", stats.total)
	}
	if _, err := s.repo.Finish(ctx, id, status, stats.total, stats.processed, stats.failed, outputKey, jobErr); err != nil {
		return err
	}
	return nil
}

// batchStats accumulates counters across a job's chunks.
type batchStats struct {
	total     int
	processed int
	failed    int
	cancelled bool
}

// score reads the job's input, scores it chunk by chunk, and returns the result
// file's bytes.
//
// The result file is assembled in memory. That bounds a job at roughly the
// input's size in RAM, which is the accepted MVP trade for a single-writer CSV;
// a multi-part streaming writer is the natural next step when jobs outgrow it.
func (s *BatchService) score(ctx context.Context, job *BatchJob) ([]byte, batchStats, error) {
	var stats batchStats

	rc, err := s.store.Get(ctx, job.InputKey)
	if err != nil {
		return nil, stats, fmt.Errorf("batch prediction: read input %s: %w", job.InputKey, err)
	}
	defer rc.Close()

	reader, err := newRowReader(job.InputFormat, rc)
	if err != nil {
		return nil, stats, err
	}

	fields := ai_capability.InputFields(job.InputSchema)
	predictionColumn := resolvePredictionColumn(job.OutputSchema, reader.Columns())

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := append(append([]string{}, reader.Columns()...), predictionColumn, probabilitiesColumn, errorColumn)
	if err := w.Write(header); err != nil {
		return nil, stats, fmt.Errorf("batch prediction: write header: %w", err)
	}

	for {
		chunk, err := reader.Next(s.chunkSize, fields)
		if err != nil {
			return nil, stats, err
		}
		if len(chunk) == 0 {
			break
		}

		// A cancel between chunks stops the job without writing a result file.
		current, err := s.repo.GetByID(ctx, job.ID)
		if err != nil {
			return nil, stats, err
		}
		if current.Status == BatchCancelled {
			stats.cancelled = true
			return nil, stats, nil
		}

		results, err := s.scoreChunk(ctx, job, chunk)
		if err != nil {
			return nil, stats, err
		}
		for i, row := range chunk {
			res := results[i]
			if res.Error != "" {
				stats.failed++
			}
			if err := w.Write(resultRecord(reader.Columns(), row.raw, res)); err != nil {
				return nil, stats, fmt.Errorf("batch prediction: write row: %w", err)
			}
		}
		stats.total += len(chunk)
		stats.processed += len(chunk)
		if err := s.repo.UpdateProgress(ctx, job.ID, stats.processed, stats.failed); err != nil {
			return nil, stats, err
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, stats, fmt.Errorf("batch prediction: flush results: %w", err)
	}
	return buf.Bytes(), stats, nil
}

// scoreChunk validates each row against the capability contract and sends the
// surviving rows to the runtime, returning results index-aligned with chunk.
//
// A row that fails contract validation never reaches the runtime: its error is
// recorded in the result file and the rest of the chunk is scored normally. A
// runtime failure, by contrast, fails the whole job — it is not a property of
// any one row.
func (s *BatchService) scoreChunk(ctx context.Context, job *BatchJob, chunk []batchRow) ([]BatchRowResult, error) {
	results := make([]BatchRowResult, len(chunk))
	valid := make([]map[string]any, 0, len(chunk))
	positions := make([]int, 0, len(chunk))

	for i, row := range chunk {
		if row.err != "" {
			results[i] = BatchRowResult{Error: row.err}
			continue
		}
		coerced, issues := coerceInputs(job.InputSchema, row.typed)
		if len(issues) > 0 {
			results[i] = BatchRowResult{Error: formatIssues(issues)}
			continue
		}
		valid = append(valid, coerced)
		positions = append(positions, i)
	}
	if len(valid) == 0 {
		return results, nil
	}

	scored, err := s.predictor.PredictBatch(ctx, job.ArtifactRef, valid, job.ReferenceTime)
	if err != nil {
		return nil, err
	}
	if len(scored) != len(valid) {
		return nil, domerr.New(domerr.CodeInternal,
			fmt.Sprintf("runtime returned %d results for %d rows", len(scored), len(valid)))
	}
	for offset, position := range positions {
		results[position] = scored[offset]
	}
	return results, nil
}

// formatIssues renders contract validation failures as one result-file cell.
func formatIssues(issues []FieldError) string {
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, issue.Field+" "+issue.Issue)
	}
	return strings.Join(parts, "; ")
}

// resolvePredictionColumn names the result column, avoiding a collision with a
// source column of the same name — otherwise a source column named
// "prediction" would be silently overwritten by the model's output.
func resolvePredictionColumn(outputSchema map[string]any, sourceColumns []string) string {
	name := primaryOutputField(outputSchema)
	for _, c := range sourceColumns {
		if c == name {
			return name + "_prediction"
		}
	}
	return name
}

// resultRecord builds one CSV record: the row's source columns as they were
// read, then the prediction, probabilities and error cells.
func resultRecord(columns []string, raw map[string]string, res BatchRowResult) []string {
	rec := make([]string, 0, len(columns)+3)
	for _, c := range columns {
		rec = append(rec, raw[c])
	}
	rec = append(rec, formatCell(res.Prediction))
	rec = append(rec, formatProbabilities(res.Probabilities))
	rec = append(rec, res.Error)
	return rec
}

func formatCell(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprint(t)
	}
}

func formatProbabilities(p map[string]float64) string {
	if len(p) == 0 {
		return ""
	}
	b, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return string(b)
}

// batchRow is one input record: the raw cells as read (echoed into the result
// file) and the typed map handed to contract validation. err is set when the
// record could not be parsed at all.
type batchRow struct {
	raw   map[string]string
	typed map[string]any
	err   string
}

// rowReader streams input records in chunks and reports the source's column
// order, which the result file preserves so a caller can join predictions back
// to their inputs.
type rowReader interface {
	// Columns returns the source column names, in the order the result file
	// echoes them.
	Columns() []string
	// Next reads up to n records. It returns an empty slice at end of input.
	Next(n int, fields []ai_capability.ContractField) ([]batchRow, error)
}

func newRowReader(format string, r io.Reader) (rowReader, error) {
	switch format {
	case FormatCSV:
		return newCSVRowReader(r)
	case FormatJSONL:
		return newJSONLRowReader(r)
	default:
		return nil, domerr.New(domerr.CodeInvalidInput, "unsupported input format: "+format)
	}
}

// csvRowReader reads a header row, then coerces each cell from text to the type
// the capability contract declares — a CSV has no types of its own, so without
// this every numeric field would arrive at the validator as a string.
type csvRowReader struct {
	r       *csv.Reader
	columns []string
}

func newCSVRowReader(r io.Reader) (*csvRowReader, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err == io.EOF {
		return nil, domerr.New(domerr.CodeInvalidInput, "input file is empty")
	}
	if err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, "input file is not valid CSV: "+err.Error())
	}
	columns := make([]string, len(header))
	for i, h := range header {
		columns[i] = strings.TrimSpace(h)
	}
	return &csvRowReader{r: cr, columns: columns}, nil
}

func (c *csvRowReader) Columns() []string { return c.columns }

func (c *csvRowReader) Next(n int, fields []ai_capability.ContractField) ([]batchRow, error) {
	types := fieldTypes(fields)
	out := make([]batchRow, 0, n)
	for len(out) < n {
		rec, err := c.r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, "input file is not valid CSV: "+err.Error())
		}
		raw := make(map[string]string, len(c.columns))
		typed := make(map[string]any, len(c.columns))
		var rowErr string
		for i, col := range c.columns {
			if i >= len(rec) {
				break
			}
			cell := rec[i]
			raw[col] = cell
			// An empty cell is absent, not a zero: leaving the key out lets the
			// contract's `required` check and a derived feature's null policy
			// (P-088) each do their own job.
			if strings.TrimSpace(cell) == "" {
				continue
			}
			v, err := convertCell(types[col], cell)
			if err != nil {
				rowErr = col + " " + err.Error()
				break
			}
			typed[col] = v
		}
		out = append(out, batchRow{raw: raw, typed: typed, err: rowErr})
	}
	return out, nil
}

// convertCell parses a CSV cell into the Go type the contract's field type
// implies. Untyped and unrecognized declared types pass through as text, which
// coerceInputs then accepts or rejects.
func convertCell(t ai_capability.FieldType, cell string) (any, error) {
	switch t {
	case ai_capability.FieldNumber, ai_capability.FieldFloat, ai_capability.FieldDouble,
		ai_capability.FieldDecimal, ai_capability.FieldInteger, ai_capability.FieldInt:
		f, err := strconv.ParseFloat(cell, 64)
		if err != nil {
			return nil, fmt.Errorf("is not a number: %q", cell)
		}
		return f, nil
	case ai_capability.FieldBoolean, ai_capability.FieldBool:
		b, err := strconv.ParseBool(cell)
		if err != nil {
			return nil, fmt.Errorf("is not a boolean: %q", cell)
		}
		return b, nil
	default:
		return cell, nil
	}
}

func fieldTypes(fields []ai_capability.ContractField) map[string]ai_capability.FieldType {
	m := make(map[string]ai_capability.FieldType, len(fields))
	for _, f := range fields {
		m[f.Name] = f.Type
	}
	return m
}

// jsonlRowReader reads one JSON object per line. JSON carries its own types, so
// no coercion is needed — but the column order does not survive a map, so the
// result file's source columns are the first record's keys, sorted.
type jsonlRowReader struct {
	sc      *bufio.Scanner
	columns []string
	pending *batchRow
}

// jsonlMaxLineBytes bounds one record. bufio.Scanner's 64KB default is small
// for a wide feature row.
const jsonlMaxLineBytes = 4 << 20

func newJSONLRowReader(r io.Reader) (*jsonlRowReader, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), jsonlMaxLineBytes)
	j := &jsonlRowReader{sc: sc}
	if err := j.primeColumns(); err != nil {
		return nil, err
	}
	return j, nil
}

// primeColumns reads the first record to establish the column set, holding it
// as pending so Next still returns it.
func (j *jsonlRowReader) primeColumns() error {
	row, ok, err := j.read()
	if err != nil {
		return err
	}
	if !ok {
		return domerr.New(domerr.CodeInvalidInput, "input file is empty")
	}
	cols := make([]string, 0, len(row.raw))
	for k := range row.raw {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	j.columns = cols
	j.pending = &row
	return nil
}

func (j *jsonlRowReader) Columns() []string { return j.columns }

func (j *jsonlRowReader) Next(n int, _ []ai_capability.ContractField) ([]batchRow, error) {
	out := make([]batchRow, 0, n)
	if j.pending != nil {
		out = append(out, *j.pending)
		j.pending = nil
	}
	for len(out) < n {
		row, ok, err := j.read()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		out = append(out, row)
	}
	return out, nil
}

// read returns the next non-blank record. ok is false at end of input.
func (j *jsonlRowReader) read() (batchRow, bool, error) {
	for j.sc.Scan() {
		line := strings.TrimSpace(j.sc.Text())
		if line == "" {
			continue
		}
		var typed map[string]any
		if err := json.Unmarshal([]byte(line), &typed); err != nil {
			return batchRow{
				raw: map[string]string{},
				err: "record is not a JSON object: " + err.Error(),
			}, true, nil
		}
		raw := make(map[string]string, len(typed))
		for k, v := range typed {
			raw[k] = formatCell(v)
		}
		return batchRow{raw: raw, typed: typed}, true, nil
	}
	if err := j.sc.Err(); err != nil {
		return batchRow{}, false, fmt.Errorf("batch prediction: read input: %w", err)
	}
	return batchRow{}, false, nil
}
