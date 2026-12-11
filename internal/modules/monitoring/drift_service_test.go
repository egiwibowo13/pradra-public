package monitoring

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeDriftRepo struct {
	mu        sync.Mutex
	baselines map[uuid.UUID]*Baseline
	runs      []*DriftRun
	createErr error
}

func newFakeDriftRepo() *fakeDriftRepo {
	return &fakeDriftRepo{baselines: map[uuid.UUID]*Baseline{}}
}

func (r *fakeDriftRepo) GetBaseline(ctx context.Context, modelID uuid.UUID) (*Baseline, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.baselines[modelID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "drift baseline not found")
	}
	return b, nil
}

func (r *fakeDriftRepo) CreateBaseline(ctx context.Context, b *Baseline) (*Baseline, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *b
	cp.ID = uuid.New()
	cp.CreatedAt = time.Now()
	r.baselines[b.ModelID] = &cp
	return &cp, nil
}

// CreateRun honours ctx like a real pgx call would: a cancelled context is a
// failed write. Without this the detached-write behaviour of recordFailure
// would be untestable — the fake would happily persist on a dead context.
func (r *fakeDriftRepo) CreateRun(ctx context.Context, run *DriftRun) (*DriftRun, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.createErr != nil {
		return nil, r.createErr
	}
	cp := *run
	cp.ID = uuid.New()
	cp.CreatedAt = time.Now()
	r.runs = append(r.runs, &cp)
	return &cp, nil
}

func (r *fakeDriftRepo) GetRun(ctx context.Context, id uuid.UUID) (*DriftRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, run := range r.runs {
		if run.ID == id {
			return run, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "drift run not found")
}

func (r *fakeDriftRepo) ListRuns(ctx context.Context, p DriftRunListParams) ([]*DriftRun, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*DriftRun
	for _, run := range r.runs {
		if run.DeploymentID == p.DeploymentID {
			out = append(out, run)
		}
	}
	return out, len(out), nil
}

func (r *fakeDriftRepo) LatestRun(ctx context.Context, deploymentID uuid.UUID) (*DriftRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.runs) - 1; i >= 0; i-- {
		if r.runs[i].DeploymentID == deploymentID {
			return r.runs[i], nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "no drift run recorded for this deployment")
}

func (r *fakeDriftRepo) recorded() []*DriftRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*DriftRun(nil), r.runs...)
}

type fakeDeployments struct {
	dep     DeploymentRef
	running []DeploymentRef
	err     error
}

func (f *fakeDeployments) Get(ctx context.Context, id uuid.UUID) (DeploymentRef, error) {
	if f.err != nil {
		return DeploymentRef{}, f.err
	}
	return f.dep, nil
}

func (f *fakeDeployments) ListRunning(ctx context.Context) ([]DeploymentRef, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.running, nil
}

type fakeBaselineSource struct {
	ref BaselineSourceRef
	err error
}

func (f *fakeBaselineSource) ResolveBaselineSource(ctx context.Context, modelID uuid.UUID) (BaselineSourceRef, error) {
	return f.ref, f.err
}

type fakeCaps struct {
	columns     []string
	outputField string
	err         error
}

func (f *fakeCaps) InputColumns(ctx context.Context, id uuid.UUID) ([]string, error) {
	return f.columns, f.err
}

func (f *fakeCaps) PrimaryOutputField(ctx context.Context, id uuid.UUID) (string, error) {
	if f.outputField == "" {
		return "prediction", f.err
	}
	return f.outputField, f.err
}

type fakeSamples struct {
	samples []DriftSample
	err     error
	gotFrom time.Time
	gotTo   time.Time
}

func (f *fakeSamples) ListDriftSamples(ctx context.Context, id uuid.UUID, from, to time.Time, limit int) ([]DriftSample, error) {
	f.gotFrom, f.gotTo = from, to
	return f.samples, f.err
}

type fakeStore struct {
	body    string
	err     error
	gotKeys []string
}

func (f *fakeStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	f.gotKeys = append(f.gotKeys, key)
	if f.err != nil {
		return nil, f.err
	}
	return io.NopCloser(strings.NewReader(f.body)), nil
}

type fakeDriftMetrics struct {
	mu   sync.Mutex
	runs []*DriftRun
}

func (f *fakeDriftMetrics) ObserveDriftRun(deploymentID, capabilityID string, run *DriftRun) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, run)
}

// ── harness ──────────────────────────────────────────────────────────────────

type driftHarness struct {
	svc     *DriftService
	repo    *fakeDriftRepo
	deps    *fakeDeployments
	base    *fakeBaselineSource
	caps    *fakeCaps
	samples *fakeSamples
	store   *fakeStore
	metrics *fakeDriftMetrics
	dep     DeploymentRef
}

func newDriftHarness(t *testing.T, minSamples int) *driftHarness {
	t.Helper()
	dep := DeploymentRef{
		ID: uuid.New(), WorkspaceID: uuid.New(), CapabilityID: uuid.New(), ModelID: uuid.New(),
	}
	h := &driftHarness{
		repo:    newFakeDriftRepo(),
		deps:    &fakeDeployments{dep: dep, running: []DeploymentRef{dep}},
		base:    &fakeBaselineSource{ref: BaselineSourceRef{DatasetVersionID: uuid.New(), SourceKey: "datasets/v1.csv", TargetColumn: "churned"}},
		caps:    &fakeCaps{columns: []string{"age", "city"}},
		samples: &fakeSamples{},
		store:   &fakeStore{body: trainingCSV(400)},
		metrics: &fakeDriftMetrics{},
		dep:     dep,
	}
	h.svc = NewDriftService(h.repo, time.Hour, minSamples)
	h.svc.SetDeploymentSource(h.deps)
	h.svc.SetBaselineSource(h.base)
	h.svc.SetCapabilitySource(h.caps)
	h.svc.SetSampleSource(h.samples)
	h.svc.SetStore(h.store)
	h.svc.SetMetrics(h.metrics)
	return h
}

// inDistributionSamples builds n samples drawn from the same distribution
// trainingCSV writes: age cycles 0..99, city cycles the three labels, and one
// prediction in four is "yes" — matching the target column's 25% positive rate.
func inDistributionSamples(n int) []DriftSample {
	cities := []string{"jakarta", "bandung", "surabaya"}
	out := make([]DriftSample, n)
	for i := range out {
		label := "no"
		if i%4 == 0 {
			label = "yes"
		}
		out[i] = DriftSample{
			Inputs:  map[string]any{"age": float64(i % 100), "city": cities[i%3]},
			Outputs: map[string]any{"prediction": label},
		}
	}
	return out
}

// ── tests ────────────────────────────────────────────────────────────────────

func TestDriftRun_InDistributionTrafficScoresLow(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.samples.samples = inDistributionSamples(200)

	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("status = %q, want succeeded", run.Status)
	}
	if run.Severity != SeverityLow {
		t.Errorf("severity = %q (score %v), want low for in-distribution traffic",
			run.Severity, run.DatasetDriftScore)
	}
	if len(run.Features) != 2 {
		t.Fatalf("features = %d, want 2", len(run.Features))
	}
	if run.SampleCount != 200 {
		t.Errorf("sample_count = %d, want 200", run.SampleCount)
	}
}

// The headline dataset score is the MAX feature PSI, not the mean: one
// collapsed feature among many stable ones must still raise the alarm.
func TestDriftRun_DatasetScoreIsMaxNotMean(t *testing.T) {
	h := newDriftHarness(t, 10)
	samples := inDistributionSamples(200)
	// "age" collapses to a single out-of-range value; "city" stays healthy.
	for i := range samples {
		samples[i].Inputs["age"] = float64(99999)
	}
	h.samples.samples = samples

	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	var maxPSI, sum float64
	var city float64
	for _, f := range run.Features {
		sum += f.PSI
		if f.PSI > maxPSI {
			maxPSI = f.PSI
		}
		if f.Name == "city" {
			city = f.PSI
		}
	}
	mean := sum / float64(len(run.Features))

	if run.DatasetDriftScore != maxPSI {
		t.Errorf("dataset_drift_score = %v, want the max feature PSI %v", run.DatasetDriftScore, maxPSI)
	}
	if run.DatasetDriftScore == mean {
		t.Error("dataset_drift_score equals the mean; a single collapsed feature would be diluted")
	}
	if city > 0.1 {
		t.Errorf("city PSI = %v, want it to stay low (only age drifted)", city)
	}
	if run.Severity != SeverityHigh {
		t.Errorf("severity = %q, want high", run.Severity)
	}
}

// A caller that stops sending a declared field must register as drift, not be
// silently ignored (the model receives fill_value, and the endpoint stays green).
func TestDriftRun_DroppedInputFieldIsDrift(t *testing.T) {
	h := newDriftHarness(t, 10)
	samples := inDistributionSamples(200)
	for i := range samples {
		delete(samples[i].Inputs, "city")
	}
	h.samples.samples = samples

	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, f := range run.Features {
		if f.Name != "city" {
			continue
		}
		if f.Severity != SeverityHigh {
			t.Errorf("city severity = %q (psi %v), want high when the field stops being sent",
				f.Severity, f.PSI)
		}
		return
	}
	t.Fatal("city feature was not scored")
}

func TestDriftRun_TooFewSamplesIsSkippedNotFailed(t *testing.T) {
	h := newDriftHarness(t, 100)
	h.samples.samples = inDistributionSamples(9)

	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if run.Status != RunSkipped {
		t.Fatalf("status = %q, want skipped", run.Status)
	}
	if run.SampleCount != 9 {
		t.Errorf("sample_count = %d, want 9", run.SampleCount)
	}
	if run.DatasetDriftScore != 0 {
		t.Errorf("dataset_drift_score = %v, want 0: nothing was compared", run.DatasetDriftScore)
	}
	// The run is still persisted: "not evaluated" must be distinguishable from
	// "evaluated, no drift".
	if len(h.repo.recorded()) != 1 {
		t.Error("skipped run was not persisted")
	}
}

// Model drift compares live predictions against the training target column.
func TestDriftRun_PredictionDriftAgainstTargetDistribution(t *testing.T) {
	h := newDriftHarness(t, 10)
	samples := inDistributionSamples(200)
	// Training target is ~25% "yes"; the model now answers "yes" every time.
	for i := range samples {
		samples[i].Outputs = map[string]any{"prediction": "yes"}
	}
	h.samples.samples = samples

	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if run.PredictionDriftScore == nil {
		t.Fatal("prediction_drift_score is nil, want a score")
	}
	if severityFor(*run.PredictionDriftScore) != SeverityHigh {
		t.Errorf("prediction drift severity = %q (psi %v), want high",
			severityFor(*run.PredictionDriftScore), *run.PredictionDriftScore)
	}
	// Model drift must be able to raise the run's severity on its own: inputs
	// can look perfectly normal while the outputs collapse.
	if run.Severity != SeverityHigh {
		t.Errorf("run severity = %q, want high (driven by prediction drift)", run.Severity)
	}
}

// The prediction lives under the contract's declared output field, alongside a
// "probabilities" key. Reading the wrong key would silently score nothing.
func TestDriftRun_ReadsPredictionFromContractOutputField(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.caps.outputField = "churn_label"
	samples := inDistributionSamples(200)
	for i := range samples {
		samples[i].Outputs = map[string]any{
			"churn_label":   "yes",
			"probabilities": map[string]float64{"yes": 0.9, "no": 0.1},
		}
	}
	h.samples.samples = samples

	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if run.PredictionDriftScore == nil {
		t.Fatal("prediction_drift_score is nil: the prediction was not read from churn_label")
	}
}

func TestDriftRun_NoTargetColumnSkipsPredictionDrift(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.base.ref.TargetColumn = ""
	h.samples.samples = inDistributionSamples(200)

	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if run.PredictionDriftScore != nil {
		t.Errorf("prediction_drift_score = %v, want nil for a capability with no target",
			*run.PredictionDriftScore)
	}
	if run.Status != RunSucceeded {
		t.Errorf("status = %q, want succeeded: data drift is still computable", run.Status)
	}
}

// The baseline is built once and reused. A second run must not re-read the
// training CSV — it is immutable, and re-binning a large dataset every hour is
// the whole cost of the job.
func TestEnsureBaseline_BuiltOnceThenCached(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.samples.samples = inDistributionSamples(200)

	if _, err := h.svc.Run(context.Background(), h.dep.ID); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if _, err := h.svc.Run(context.Background(), h.dep.ID); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if len(h.store.gotKeys) != 1 {
		t.Errorf("training CSV read %d times, want 1 (baseline should be cached): %v",
			len(h.store.gotKeys), h.store.gotKeys)
	}
	if h.store.gotKeys[0] != "datasets/v1.csv" {
		t.Errorf("read key %q, want the dataset version's storage key", h.store.gotKeys[0])
	}
}

// A deployment that cannot be evaluated must leave evidence in its drift
// history, not just in the logs.
func TestDriftRun_FailurePersistsAFailedRun(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.store.err = errors.New("storage unavailable")

	_, err := h.svc.Run(context.Background(), h.dep.ID)
	if err == nil {
		t.Fatal("expected an error when the training data cannot be read")
	}
	runs := h.repo.recorded()
	if len(runs) != 1 {
		t.Fatalf("recorded %d runs, want 1 failed run", len(runs))
	}
	if runs[0].Status != RunFailed {
		t.Errorf("status = %q, want failed", runs[0].Status)
	}
	if !strings.Contains(runs[0].Error, "storage unavailable") {
		t.Errorf("error = %q, want it to carry the cause", runs[0].Error)
	}
	// A failed run must still be counted, so alerting can see the silence.
	if len(h.metrics.runs) != 1 || h.metrics.runs[0].Status != RunFailed {
		t.Error("failed run was not published to metrics")
	}
}

// A cancelled request must not also lose the record explaining why the run
// failed — the failure write runs on a detached context.
func TestDriftRun_FailureIsPersistedEvenWhenContextCancelled(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.store.err = context.Canceled

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := h.svc.Run(ctx, h.dep.ID); err == nil {
		t.Fatal("expected an error")
	}
	if len(h.repo.recorded()) != 1 {
		t.Error("failed run was dropped because the caller's context was cancelled")
	}
}

func TestDriftRun_WindowIsTrailing(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.samples.samples = inDistributionSamples(200)

	before := time.Now().UTC()
	run, err := h.svc.Run(context.Background(), h.dep.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := run.WindowEnd.Sub(run.WindowStart); got != time.Hour {
		t.Errorf("window = %v, want 1h", got)
	}
	if run.WindowEnd.Before(before) {
		t.Error("window_end is before the call started")
	}
	if !h.samples.gotFrom.Equal(run.WindowStart) || !h.samples.gotTo.Equal(run.WindowEnd) {
		t.Error("history was queried over a different window than the run recorded")
	}
}

func TestDriftService_NotWiredReturnsUnavailable(t *testing.T) {
	svc := NewDriftService(newFakeDriftRepo(), time.Hour, 10)
	_, err := svc.Run(context.Background(), uuid.New())
	if !errors.Is(err, ErrDriftUnavailable) {
		t.Fatalf("err = %v, want ErrDriftUnavailable", err)
	}
}

func TestDriftService_SchedulerDisabledWithoutInterval(t *testing.T) {
	h := newDriftHarness(t, 10)
	stop := h.svc.StartScheduler()
	stop() // must not block or panic
	if len(h.repo.recorded()) != 0 {
		t.Error("scheduler ran with no interval configured")
	}
}

func TestDriftService_SchedulerSweepsRunningDeployments(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.samples.samples = inDistributionSamples(200)
	h.svc.SetInterval(20 * time.Millisecond)

	stop := h.svc.StartScheduler()
	deadline := time.After(2 * time.Second)
	for {
		if len(h.repo.recorded()) > 0 {
			break
		}
		select {
		case <-deadline:
			stop()
			t.Fatal("scheduler recorded no runs within the deadline")
		case <-time.After(5 * time.Millisecond):
		}
	}
	stop()

	runs := h.repo.recorded()
	if runs[0].DeploymentID != h.dep.ID {
		t.Errorf("swept deployment %s, want %s", runs[0].DeploymentID, h.dep.ID)
	}
}

// One deployment's failure must not abort the sweep of the others.
func TestDriftService_SweepContinuesPastAFailure(t *testing.T) {
	h := newDriftHarness(t, 10)
	bad := DeploymentRef{ID: uuid.New(), WorkspaceID: h.dep.WorkspaceID, CapabilityID: h.dep.CapabilityID, ModelID: uuid.New()}
	h.deps.running = []DeploymentRef{bad, h.dep}
	h.samples.samples = inDistributionSamples(200)

	// The bad deployment's model resolves to a CSV whose columns don't overlap
	// the contract, so its baseline cannot be built.
	h.caps.columns = []string{"age", "city"}
	failing := &failingOnceStore{inner: h.store, failFor: 1}
	h.svc.SetStore(failing)

	h.svc.sweep(context.Background())

	runs := h.repo.recorded()
	if len(runs) != 2 {
		t.Fatalf("recorded %d runs, want 2 (one failed, one succeeded)", len(runs))
	}
	var sawFailed, sawSucceeded bool
	for _, r := range runs {
		switch r.Status {
		case RunFailed:
			sawFailed = true
		case RunSucceeded:
			sawSucceeded = true
		}
	}
	if !sawFailed || !sawSucceeded {
		t.Errorf("sweep results = %+v, want one failed and one succeeded", runs)
	}
}

type failingOnceStore struct {
	inner   *fakeStore
	calls   int
	failFor int
}

func (f *failingOnceStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	f.calls++
	if f.calls <= f.failFor {
		return nil, fmt.Errorf("transient storage error")
	}
	return f.inner.Get(ctx, key)
}
