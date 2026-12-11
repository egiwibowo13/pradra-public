package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/queue"
)

const (
	// defaultSweepInterval is how often the scheduler fires due schedules and
	// expires parked approvals.
	defaultSweepInterval = time.Minute

	// maxCapabilityAttempts / maxExternalAttempts bound the per-step retry policy.
	// A capability step retries a MODEL_UNAVAILABLE/timeout; an external action
	// retries only when the connector is declared idempotent. Condition and
	// transform steps are deterministic and never retry.
	maxCapabilityAttempts = 3
	maxExternalAttempts   = 3

	// runTimeout bounds one background run so a lost external call cannot leave a
	// run wedged in `running` forever.
	runTimeout = 30 * time.Minute
)

// Service owns workflow definitions and drives run execution. Like retraining
// it orchestrates other modules through narrow interfaces and owns no compute
// plane of its own.
type Service struct {
	repo       Repository
	caps       CapabilitySource
	deploys    DeploymentResolver
	predictor  Predictor
	connectors ConnectorSource
	external   ExternalActionExecutor
	notify     Notifier

	queue   queue.Queue
	subject string

	sweepInterval time.Duration
	retryBackoff  time.Duration
	log           *slog.Logger
	now           func() time.Time
}

// NewService builds a Service. Collaborators are wired with Set*; Trigger fails
// with a 503-shaped error when a required one is missing rather than panicking.
func NewService(repo Repository, q queue.Queue, subject string) *Service {
	if subject == "" {
		subject = "workflow-runs"
	}
	return &Service{
		repo:          repo,
		queue:         q,
		subject:       subject,
		sweepInterval: defaultSweepInterval,
		retryBackoff:  2 * time.Second,
		log:           slog.Default(),
		now:           func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetCapabilitySource(c CapabilitySource)             { s.caps = c }
func (s *Service) SetDeploymentResolver(d DeploymentResolver)         { s.deploys = d }
func (s *Service) SetPredictor(p Predictor)                           { s.predictor = p }
func (s *Service) SetConnectorSource(c ConnectorSource)               { s.connectors = c }
func (s *Service) SetExternalActionExecutor(e ExternalActionExecutor) { s.external = e }
func (s *Service) SetNotifier(n Notifier)                             { s.notify = n }
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}
func (s *Service) SetSweepInterval(d time.Duration) { s.sweepInterval = d }
func (s *Service) SetRetryBackoff(d time.Duration) {
	if d >= 0 {
		s.retryBackoff = d
	}
}

// ErrWorkflowUnavailable is returned when the executor collaborators are not
// wired. The HTTP layer maps it to 503.
var ErrWorkflowUnavailable = domerr.New(domerr.CodeInternal, "workflow engine is not configured")

func (s *Service) ready() error {
	if s.repo == nil || s.caps == nil {
		return ErrWorkflowUnavailable
	}
	return nil
}

// ── definitions ──────────────────────────────────────────────────────────────

// Create validates the definition and stores the workflow with its first
// version. A workflow whose definition is invalid is still created — so the
// editor can show the issues — but its version is flagged invalid and no run can
// start against it.
func (s *Service) Create(ctx context.Context, in UpsertInput) (*Workflow, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := validateMeta(in); err != nil {
		return nil, err
	}
	// Fail loudly at save: a definition whose graph or contract mapping does not
	// hold is refused here, so it can never fail row-by-row at run time (the
	// P-089 philosophy). Nothing is persisted.
	if issues := s.validate(ctx, in.Definition, in.WorkspaceID); len(issues) > 0 {
		return nil, invalidDefinitionError(issues)
	}
	w := s.newWorkflow(in)
	v := &Version{
		Definition:       in.Definition,
		ValidationStatus: Valid,
		CreatedBy:        in.UpdatedBy,
	}
	return s.repo.CreateWithVersion(ctx, w, v)
}

// Update stores a new version of an existing workflow, re-validating the
// definition. It becomes the current (runnable) version only if it is valid.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpsertInput) (*Workflow, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	existing, err := s.repo.GetWorkflow(ctx, id)
	if err != nil {
		return nil, err
	}
	in.WorkspaceID = existing.WorkspaceID // a workflow never changes workspace
	if err := validateMeta(in); err != nil {
		return nil, err
	}
	// As on create, an invalid new definition is refused at save; the previously
	// saved (valid) version stays current and runnable.
	if issues := s.validate(ctx, in.Definition, in.WorkspaceID); len(issues) > 0 {
		return nil, invalidDefinitionError(issues)
	}
	w := s.newWorkflow(in)
	w.ID = id
	w.Status = existing.Status // an update must not silently un-archive/enable
	v := &Version{
		Definition:       in.Definition,
		ValidationStatus: Valid,
		CreatedBy:        in.UpdatedBy,
	}
	return s.repo.AddVersion(ctx, w, v)
}

// invalidDefinitionError renders save-time validation issues as a 422 with one
// detail per issue, so an editor can point at the offending step/field.
func invalidDefinitionError(issues []ValidationIssue) error {
	details := make([]domerr.Detail, 0, len(issues))
	for _, iss := range issues {
		field := iss.Field
		if iss.Step != "" {
			field = "steps." + iss.Step + "." + iss.Field
		}
		details = append(details, domerr.Detail{Field: field, Issue: iss.Issue})
	}
	return domerr.NewWithDetails(domerr.CodeInvalidInput, "workflow definition is invalid", details...)
}

func (s *Service) newWorkflow(in UpsertInput) *Workflow {
	status := WorkflowActive
	w := &Workflow{
		WorkspaceID:             in.WorkspaceID,
		Name:                    strings.TrimSpace(in.Name),
		Description:             in.Description,
		Status:                  status,
		ScheduleEnabled:         in.ScheduleEnabled,
		ScheduleIntervalSeconds: in.ScheduleIntervalSeconds,
		UpdatedBy:               in.UpdatedBy,
	}
	if in.ScheduleEnabled {
		if d, ok := w.ScheduleInterval(); ok {
			t := s.now().Add(d)
			w.NextRunAt = &t
		}
	}
	return w
}

func validateMeta(in UpsertInput) error {
	if in.WorkspaceID == (uuid.UUID{}) {
		return domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if strings.TrimSpace(in.Name) == "" {
		return domerr.New(domerr.CodeInvalidInput, "name is required")
	}
	if in.ScheduleEnabled && (in.ScheduleIntervalSeconds == nil || *in.ScheduleIntervalSeconds <= 0) {
		return domerr.New(domerr.CodeInvalidInput, "schedule_interval_seconds must be positive when the schedule is enabled")
	}
	return nil
}

// Get returns a workflow with its current version.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Workflow, error) {
	return s.repo.GetWorkflow(ctx, id)
}

// List returns a page of a workspace's workflows.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, page, pageSize int) ([]*Workflow, int, error) {
	if workspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return s.repo.ListWorkflows(ctx, workspaceID, page, pageSize)
}

// Delete soft-deletes and disarms a workflow.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteWorkflow(ctx, id)
}

// GetRun returns a run with its step runs.
func (s *Service) GetRun(ctx context.Context, id uuid.UUID) (*Run, error) {
	return s.repo.GetRun(ctx, id)
}

// ListRuns returns a page of a workflow's run history.
func (s *Service) ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error) {
	return s.repo.ListRuns(ctx, p)
}

// ── triggering ───────────────────────────────────────────────────────────────

// TriggerInput starts a run.
type TriggerInput struct {
	WorkflowID uuid.UUID
	Trigger    RunTrigger
	Input      map[string]any
	CreatedBy  *uuid.UUID
}

// Trigger starts a run of a workflow's current version after its guards allow
// it, snapshots the version and each capability's active deployment, and
// dispatches execution to the background. It returns as soon as the run is
// recorded (202 + status_url).
func (s *Service) Trigger(ctx context.Context, in TriggerInput) (*Run, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if !in.Trigger.valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid trigger")
	}
	w, err := s.repo.GetWorkflow(ctx, in.WorkflowID)
	if err != nil {
		return nil, err
	}
	if w.Status == WorkflowArchived {
		return nil, domerr.New(domerr.CodeConflict, "workflow is archived")
	}
	// A disabled workflow keeps its manual button but goes quiet for automation,
	// exactly as a disabled retraining policy does.
	if w.Status == WorkflowDisabled && in.Trigger != RunTriggerAPI {
		return nil, domerr.New(domerr.CodeConflict, "workflow is disabled; automated triggers are off")
	}
	if w.CurrentVersion == nil || w.CurrentVersion.ValidationStatus != Valid {
		return nil, domerr.New(domerr.CodeConflict,
			"workflow has no valid version to run; fix the definition validation errors first")
	}
	def := w.CurrentVersion.Definition

	// Contract-drift guard: a capability's contract may have changed since this
	// version was saved. Re-validate now; if the graph no longer holds, flag the
	// version invalid and refuse — the workflow must not start and then fail
	// mid-run, and it must not run again until it is re-saved (re-validated).
	if issues := s.validate(ctx, def, w.WorkspaceID); len(issues) > 0 {
		if err := s.repo.MarkVersionInvalid(ctx, w.CurrentVersion.ID, issues); err != nil {
			s.log.Warn("workflow: mark version invalid", "version_id", w.CurrentVersion.ID, "err", err)
		}
		return nil, domerr.New(domerr.CodeConflict,
			"workflow definition is no longer valid (a referenced contract likely changed); re-save the workflow to re-validate it")
	}

	snapshot := Snapshot{Definition: def, Deployments: map[string]DeploymentRef{}}
	if err := s.snapshotDeployments(ctx, def, snapshot.Deployments); err != nil {
		return nil, err
	}

	run := &Run{
		WorkflowID:        w.ID,
		WorkflowVersionID: w.CurrentVersion.ID,
		WorkspaceID:       w.WorkspaceID,
		Trigger:           in.Trigger,
		Status:            RunQueued,
		Input:             orEmptyMap(in.Input),
		Snapshot:          snapshot,
		CreatedBy:         in.CreatedBy,
	}
	created, err := s.repo.CreateRun(ctx, run)
	if err != nil {
		return nil, err
	}
	if in.Trigger == RunTriggerSchedule {
		next := s.nextRunAt(w)
		if err := s.repo.TouchSchedule(ctx, w.ID, s.now(), next); err != nil {
			s.log.Warn("workflow: touch schedule", "workflow_id", w.ID, "err", err)
		}
	}
	s.dispatch(ctx, created.ID)
	return created, nil
}

// snapshotDeployments freezes each capability step's active deployment at run
// start. A capability with no running deployment fails the trigger up front
// rather than the run stalling at that step — the workflow cannot run at all
// without every predictive node deployed.
func (s *Service) snapshotDeployments(ctx context.Context, def Definition, into map[string]DeploymentRef) error {
	if s.deploys == nil {
		return nil // no resolver wired (dev): the capability step relies on the live route
	}
	for _, st := range def.Steps {
		if st.Type != StepCapability || st.CapabilityID == nil {
			continue
		}
		key := st.CapabilityID.String()
		if _, done := into[key]; done {
			continue
		}
		ref, ok, err := s.deploys.ActiveDeployment(ctx, *st.CapabilityID)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.New(domerr.CodeConflict,
				fmt.Sprintf("capability %s (step %q) has no active deployment; deploy it before running the workflow", key, st.Key))
		}
		into[key] = ref
	}
	return nil
}

func (s *Service) nextRunAt(w *Workflow) *time.Time {
	d, ok := w.ScheduleInterval()
	if !w.ScheduleEnabled || !ok {
		return nil
	}
	t := s.now().Add(d)
	return &t
}

// dispatch hands a run to the queue worker, or runs it inline when no broker is
// configured (dev/tests), mirroring the batch-prediction pattern.
func (s *Service) dispatch(ctx context.Context, runID uuid.UUID) {
	if s.queue != nil {
		payload, _ := json.Marshal(map[string]string{"run_id": runID.String()})
		if err := s.queue.Publish(ctx, s.subject, queue.Message{ID: runID.String(), Body: payload}); err != nil {
			s.log.Warn("workflow: publish run", "run_id", runID, "err", err)
		}
		return
	}
	go func() {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), runTimeout)
		defer cancel()
		if err := s.Execute(bg, runID); err != nil {
			s.log.Error("workflow: run failed", "run_id", runID, "err", err)
		}
	}()
}

// StartWorker subscribes the run executor to the queue. The returned function
// unsubscribes. A no-op when no broker is configured.
func (s *Service) StartWorker() (func() error, error) {
	if s.queue == nil {
		return func() error { return nil }, nil
	}
	return s.queue.Subscribe(s.subject, func(ctx context.Context, m queue.Message) error {
		id, err := uuid.Parse(m.ID)
		if err != nil {
			return err
		}
		return s.Execute(ctx, id)
	})
}
