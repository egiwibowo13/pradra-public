package monitoring

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// DeploymentSource resolves the deployments drift detection observes.
// Implemented by an adapter over the deployment service in cmd/aiforge, so the
// monitoring module does not depend on the deployment module.
type DeploymentSource interface {
	Get(ctx context.Context, id uuid.UUID) (DeploymentRef, error)
	ListRunning(ctx context.Context) ([]DeploymentRef, error)
}

// BaselineSource resolves the immutable training data behind a model version:
// model → feature set version → dataset version.
type BaselineSource interface {
	ResolveBaselineSource(ctx context.Context, modelID uuid.UUID) (BaselineSourceRef, error)
}

// CapabilityContractSource exposes the two pieces of a capability's contract
// drift detection needs. InputColumns are the fields a caller actually sends —
// not the feature set's internal feature names — and therefore the keys
// prediction history holds. PrimaryOutputField is the key the served
// prediction is stored under, which is what the model-drift comparison reads.
type CapabilityContractSource interface {
	InputColumns(ctx context.Context, capabilityID uuid.UUID) ([]string, error)
	PrimaryOutputField(ctx context.Context, capabilityID uuid.UUID) (string, error)
}

// DriftSampleSource reads served predictions for a deployment in a time window.
// Implemented by an adapter over the prediction history service.
type DriftSampleSource interface {
	ListDriftSamples(ctx context.Context, deploymentID uuid.UUID, from, to time.Time, limit int) ([]DriftSample, error)
}

// ObjectGetter reads the training CSV from object storage.
type ObjectGetter interface {
	Get(ctx context.Context, key string) (io.ReadCloser, error)
}

// DriftMetricsRecorder publishes drift scores as Prometheus gauges so the
// P-072 alert rules fire on them exactly as they do on latency and error rate.
// The drift job computes and stores; Prometheus decides when that is an alert.
type DriftMetricsRecorder interface {
	ObserveDriftRun(deploymentID, capabilityID string, run *DriftRun)
}

const (
	// defaultDriftWindow is the trailing span of prediction history compared
	// against the baseline.
	defaultDriftWindow = 24 * time.Hour

	// defaultMinSamples is the fewest live predictions a window must hold
	// before a comparison means anything. Below it the run is recorded as
	// skipped: a PSI computed from a handful of rows is noise, and alerting on
	// noise is how a drift alert gets muted forever.
	defaultMinSamples = 100

	// maxDriftSamples bounds how many history rows one run pulls into memory.
	maxDriftSamples = 50_000

	// driftRunTimeout bounds one scheduled deployment's evaluation so a slow
	// storage read cannot stall the whole sweep.
	driftRunTimeout = 5 * time.Minute
)

// DriftService detects data drift (live inputs vs the training distribution)
// and model drift (live predictions vs the training target distribution) for a
// deployment, per docs/16.
//
// Baselines are built lazily on first use rather than at training time. A
// model's feature set version pins exactly one dataset version, dataset
// versions are immutable and are never hard-deleted, so a baseline built now
// is byte-for-byte the baseline that would have been built when training
// finished — with the advantage that a model that is never deployed never pays
// for one.
type DriftService struct {
	repo        DriftRepository
	deployments DeploymentSource
	baselines   BaselineSource
	caps        CapabilityContractSource
	history     DriftSampleSource
	store       ObjectGetter
	metrics     DriftMetricsRecorder

	window     time.Duration
	minSamples int
	interval   time.Duration
	log        *slog.Logger
}

// NewDriftService builds a DriftService. Every collaborator except repo may be
// nil; Run then fails cleanly with ErrDriftUnavailable rather than panicking,
// matching the nil-safe wiring used for storage and the training runtime.
func NewDriftService(repo DriftRepository, window time.Duration, minSamples int) *DriftService {
	if window <= 0 {
		window = defaultDriftWindow
	}
	if minSamples <= 0 {
		minSamples = defaultMinSamples
	}
	return &DriftService{
		repo:       repo,
		window:     window,
		minSamples: minSamples,
		log:        slog.Default(),
	}
}

// SetDeploymentSource wires the deployment lookup.
func (s *DriftService) SetDeploymentSource(d DeploymentSource) { s.deployments = d }

// SetBaselineSource wires the model → dataset version resolution.
func (s *DriftService) SetBaselineSource(b BaselineSource) { s.baselines = b }

// SetCapabilitySource wires the contract input-column lookup.
func (s *DriftService) SetCapabilitySource(c CapabilityContractSource) { s.caps = c }

// SetSampleSource wires the prediction history reader.
func (s *DriftService) SetSampleSource(h DriftSampleSource) { s.history = h }

// SetStore wires object storage (the training CSV reader).
func (s *DriftService) SetStore(o ObjectGetter) { s.store = o }

// SetMetrics wires the Prometheus gauge recorder.
func (s *DriftService) SetMetrics(m DriftMetricsRecorder) { s.metrics = m }

// SetInterval sets the scheduler tick; <= 0 disables the scheduler.
func (s *DriftService) SetInterval(d time.Duration) { s.interval = d }

// SetLogger overrides the default logger.
func (s *DriftService) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ErrDriftUnavailable is returned when drift detection has no storage, no
// deployment source, or no history source configured. The HTTP layer maps it
// to 503.
var ErrDriftUnavailable = domerr.New(domerr.CodeInternal, "drift detection is not configured")

func (s *DriftService) ready() error {
	if s.repo == nil || s.deployments == nil || s.baselines == nil ||
		s.caps == nil || s.history == nil || s.store == nil {
		return ErrDriftUnavailable
	}
	return nil
}

// EnsureBaseline returns the model's stored baseline, building and persisting
// it from the training dataset version on first call.
func (s *DriftService) EnsureBaseline(ctx context.Context, dep DeploymentRef) (*Baseline, error) {
	b, err := s.repo.GetBaseline(ctx, dep.ModelID)
	if err == nil {
		return b, nil
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		return nil, err
	}

	src, err := s.baselines.ResolveBaselineSource(ctx, dep.ModelID)
	if err != nil {
		return nil, err
	}
	if src.SourceKey == "" {
		return nil, domerr.New(domerr.CodeNotFound, "training dataset version has no storage key")
	}
	columns, err := s.caps.InputColumns(ctx, dep.CapabilityID)
	if err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"capability declares no input fields: nothing to compare against the training distribution")
	}

	rc, err := s.store.Get(ctx, src.SourceKey)
	if err != nil {
		return nil, fmt.Errorf("monitoring: open training data: %w", err)
	}
	defer rc.Close()

	features, target, rowCount, err := buildBaseline(rc, columns, src.TargetColumn)
	if err != nil {
		return nil, err
	}
	return s.repo.CreateBaseline(ctx, &Baseline{
		WorkspaceID:      dep.WorkspaceID,
		ModelID:          dep.ModelID,
		DatasetVersionID: src.DatasetVersionID,
		RowCount:         rowCount,
		Features:         features,
		Target:           target,
	})
}

// Run evaluates drift for one deployment over the trailing window and records
// the result. A window with too little traffic yields a persisted `skipped`
// run, not an error: the caller asked whether the deployment has drifted, and
// "not enough evidence" is an answer.
//
// A failure to build the baseline or read history is persisted as a `failed`
// run before the error is returned, so a deployment that is silently
// unmonitorable shows up in its drift history instead of only in the logs.
func (s *DriftService) Run(ctx context.Context, deploymentID uuid.UUID) (*DriftRun, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	dep, err := s.deployments.Get(ctx, deploymentID)
	if err != nil {
		return nil, err
	}
	return s.runFor(ctx, dep)
}

func (s *DriftService) runFor(ctx context.Context, dep DeploymentRef) (*DriftRun, error) {
	end := time.Now().UTC()
	start := end.Add(-s.window)
	run := &DriftRun{
		WorkspaceID:  dep.WorkspaceID,
		DeploymentID: dep.ID,
		ModelID:      dep.ModelID,
		WindowStart:  start,
		WindowEnd:    end,
		Severity:     SeverityLow,
	}

	baseline, err := s.EnsureBaseline(ctx, dep)
	if err != nil {
		return s.recordFailure(ctx, dep, run, err)
	}
	samples, err := s.history.ListDriftSamples(ctx, dep.ID, start, end, maxDriftSamples)
	if err != nil {
		return s.recordFailure(ctx, dep, run, err)
	}

	run.SampleCount = len(samples)
	if len(samples) < s.minSamples {
		run.Status = RunSkipped
		return s.record(ctx, dep, run)
	}

	run.Status = RunSucceeded
	run.Features = make([]FeatureDrift, 0, len(baseline.Features))
	for _, col := range baseline.Features {
		psi, kl := col.scores(inputValues(samples, col.Name))
		run.Features = append(run.Features, FeatureDrift{
			Name: col.Name, Kind: col.Kind, PSI: psi, KL: kl, Severity: severityFor(psi),
		})
		if psi > run.DatasetDriftScore {
			run.DatasetDriftScore = psi
		}
	}
	run.Severity = severityFor(run.DatasetDriftScore)

	// Model drift: the live prediction distribution against the training
	// target distribution. Skipped when the feature set declares no target
	// (unsupervised capabilities) or when too few samples carried a prediction.
	if baseline.Target != nil {
		field, err := s.caps.PrimaryOutputField(ctx, dep.CapabilityID)
		if err != nil {
			return s.recordFailure(ctx, dep, run, err)
		}
		if preds := predictionValues(samples, field); len(preds) >= s.minSamples {
			psi, _ := baseline.Target.scores(preds)
			run.PredictionDriftScore = &psi
			if sev := severityFor(psi); severityRank(sev) > severityRank(run.Severity) {
				run.Severity = sev
			}
		}
	}
	return s.record(ctx, dep, run)
}

// record persists the run and publishes its gauges.
func (s *DriftService) record(ctx context.Context, dep DeploymentRef, run *DriftRun) (*DriftRun, error) {
	out, err := s.repo.CreateRun(ctx, run)
	if err != nil {
		return nil, err
	}
	if s.metrics != nil {
		s.metrics.ObserveDriftRun(dep.ID.String(), dep.CapabilityID.String(), out)
	}
	return out, nil
}

// recordFailure persists a failed run and counts it, then returns the original
// error. A failure to persist the failure is logged, not propagated over it —
// the caller wants to know why drift could not be computed, not why the record
// of that could not be written.
//
// The persist runs on a background context: the common cause of a failed run is
// a cancelled or timed-out ctx, and reusing it here would drop exactly the
// record explaining the timeout.
func (s *DriftService) recordFailure(ctx context.Context, dep DeploymentRef, run *DriftRun, cause error) (*DriftRun, error) {
	run.Status = RunFailed
	run.Error = cause.Error()

	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := s.repo.CreateRun(writeCtx, run); err != nil {
		s.log.Error("drift: record failed run", "deployment_id", run.DeploymentID, "err", err)
	}
	if s.metrics != nil {
		s.metrics.ObserveDriftRun(dep.ID.String(), dep.CapabilityID.String(), run)
	}
	return nil, cause
}

// LatestRun returns the most recent drift run for a deployment.
func (s *DriftService) LatestRun(ctx context.Context, deploymentID uuid.UUID) (*DriftRun, error) {
	if s.repo == nil {
		return nil, ErrDriftUnavailable
	}
	return s.repo.LatestRun(ctx, deploymentID)
}

// ListRuns returns a page of a deployment's drift run history.
func (s *DriftService) ListRuns(ctx context.Context, p DriftRunListParams) ([]*DriftRun, int, error) {
	if s.repo == nil {
		return nil, 0, ErrDriftUnavailable
	}
	return s.repo.ListRuns(ctx, p)
}

// StartScheduler runs a drift evaluation for every running deployment on each
// tick, until the returned stop function is called. It returns a no-op stopper
// when the interval is unset or the service is not fully wired, so a control
// plane without object storage still boots.
func (s *DriftService) StartScheduler() func() {
	if s.interval <= 0 || s.ready() != nil {
		s.log.Info("drift: scheduler disabled", "interval", s.interval)
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(s.interval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				s.sweep(context.Background())
			}
		}
	}()
	s.log.Info("drift: scheduler started", "interval", s.interval, "window", s.window)
	return func() {
		close(stop)
		<-done
	}
}

// sweep evaluates every running deployment sequentially. One deployment's
// failure is logged and does not abort the others.
func (s *DriftService) sweep(ctx context.Context) {
	deps, err := s.deployments.ListRunning(ctx)
	if err != nil {
		s.log.Error("drift: list running deployments", "err", err)
		return
	}
	for _, dep := range deps {
		runCtx, cancel := context.WithTimeout(ctx, driftRunTimeout)
		run, err := s.runFor(runCtx, dep)
		cancel()
		if err != nil {
			s.log.Error("drift: run failed", "deployment_id", dep.ID, "err", err)
			continue
		}
		s.log.Info("drift: run recorded",
			"deployment_id", dep.ID, "status", run.Status,
			"samples", run.SampleCount, "dataset_drift_score", run.DatasetDriftScore,
			"severity", run.Severity)
	}
}

// inputValues pulls one column out of every sample. A sample that omits the
// key contributes a nil, which the baseline counts as missing — an input the
// caller stopped sending is drift, not an absent data point.
func inputValues(samples []DriftSample, column string) []any {
	out := make([]any, 0, len(samples))
	for _, s := range samples {
		out = append(out, s.Inputs[column])
	}
	return out
}

// predictionValues pulls the predicted value out of every sample's outputs,
// skipping samples that carry none. The serving path stores the prediction
// under the capability contract's first declared output field, alongside a
// "probabilities" key for classifiers — so the field name has to come from the
// contract rather than being guessed from the shape of the map.
func predictionValues(samples []DriftSample, field string) []any {
	if field == "" {
		field = "prediction"
	}
	out := make([]any, 0, len(samples))
	for _, s := range samples {
		if v, ok := s.Outputs[field]; ok {
			out = append(out, v)
		}
	}
	return out
}

func severityRank(s Severity) int {
	switch s {
	case SeverityHigh:
		return 2
	case SeverityMedium:
		return 1
	default:
		return 0
	}
}
