package finetune

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fineTuneTimeout bounds one run. A fine-tune (self-hosted GPU or a provider
// job) is minutes-to-hours; a run that outlives this is failed rather than left
// running forever.
const fineTuneTimeout = 6 * time.Hour

// Service owns fine-tune consent and jobs (P-144). It orchestrates a run through
// the pluggable Runner for its path, records the experiment, books the cost, and
// registers the resulting model as a candidate adapter. It deliberately owns no
// promotion path: pinning, evaluation, and activation stay the existing
// generative flow, so a fine-tuned model clears the same acceptance gate a
// hand-built one does.
type Service struct {
	repo    Repository
	caps    CapabilitySource
	data    DataSource
	cost    CostGuard
	factory CandidateFactory

	// runners is keyed by Path; a missing runner for a submitted path is a
	// configuration error surfaced as 503, not a panic.
	runners map[Path]Runner

	log *slog.Logger
	now func() time.Time
}

// NewService builds a Service. Collaborators are wired with the Set* methods.
func NewService(repo Repository) *Service {
	return &Service{
		repo:    repo,
		runners: map[Path]Runner{},
		log:     slog.Default(),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetCapabilitySource(c CapabilitySource) { s.caps = c }
func (s *Service) SetDataSource(d DataSource)             { s.data = d }
func (s *Service) SetCostGuard(c CostGuard)               { s.cost = c }
func (s *Service) SetCandidateFactory(f CandidateFactory) { s.factory = f }

// SetRunner registers the runner for a path (self-hosted or provider).
func (s *Service) SetRunner(path Path, r Runner) {
	if r != nil {
		s.runners[path] = r
	}
}

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── consent ──────────────────────────────────────────────────────────────────

// GrantConsent records an org's explicit consent to upload training data to a
// provider. The self-hosted path never needs consent (data stays in the
// platform), so consenting to it is refused as meaningless.
func (s *Service) GrantConsent(ctx context.Context, orgID uuid.UUID, provider, note string, grantedBy *uuid.UUID) (*Consent, error) {
	provider = strings.TrimSpace(provider)
	if orgID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	if provider == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "provider is required")
	}
	if provider == string(PathSelfHosted) {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"the self-hosted path uploads no data to a provider; consent does not apply")
	}
	return s.repo.GrantConsent(ctx, orgID, provider, strings.TrimSpace(note), grantedBy)
}

// RevokeConsent withdraws an org's consent for a provider. Existing jobs are
// unaffected — consent is checked at submit time — but no new provider-path job
// for this provider can start until it is granted again.
func (s *Service) RevokeConsent(ctx context.Context, orgID uuid.UUID, provider string) error {
	return s.repo.RevokeConsent(ctx, orgID, strings.TrimSpace(provider))
}

// GetConsent returns the live consent for (org, provider).
func (s *Service) GetConsent(ctx context.Context, orgID uuid.UUID, provider string) (*Consent, error) {
	return s.repo.GetConsent(ctx, orgID, strings.TrimSpace(provider))
}

// ListConsents returns an org's live consents.
func (s *Service) ListConsents(ctx context.Context, orgID uuid.UUID) ([]*Consent, error) {
	return s.repo.ListConsents(ctx, orgID)
}

// requireConsent refuses a provider-path submit without a recorded org consent
// for that provider. This is the data-egress gate: uploading training data to a
// provider without explicit, recorded consent is refused by default.
func (s *Service) requireConsent(ctx context.Context, orgID uuid.UUID, provider string) error {
	_, err := s.repo.GetConsent(ctx, orgID, provider)
	if err == nil {
		return nil
	}
	if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
		return domerr.New(domerr.CodeForbidden, fmt.Sprintf(
			"uploading training data to %q requires org consent; grant it before submitting a provider fine-tune", provider))
	}
	return err
}

// ── submit ───────────────────────────────────────────────────────────────────

// Submit validates the request, enforces the consent (provider path) and budget
// (per-org) gates, records the job, and dispatches the run in the background so
// an HTTP caller is not held open for the length of a fine-tune.
func (s *Service) Submit(ctx context.Context, in SubmitInput) (*Job, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}

	// Tenant boundary: the target capability must live in the submitted workspace.
	if s.caps != nil {
		wsID, err := s.caps.WorkspaceOf(ctx, in.CapabilityID)
		if err != nil {
			return nil, err
		}
		if wsID != in.WorkspaceID {
			return nil, domerr.New(domerr.CodeNotFound, "capability not found in this workspace")
		}
	}

	// Consent gate — provider path only. Refused by default. Checked before the
	// runner-availability check so the consent decision surfaces (403) even where
	// the provider backend is not yet wired.
	if in.Path == PathProvider {
		if err := s.requireConsent(ctx, in.OrgID, in.Provider); err != nil {
			return nil, err
		}
	}

	// Budget gate — a fine-tune whose org budget is already spent does not start.
	if s.cost != nil {
		if err := s.cost.Check(ctx, in.OrgID); err != nil {
			return nil, err
		}
	}

	// The path must have a runner wired (i.e. be an enabled path on this control
	// plane) before a job is recorded.
	if _, ok := s.runners[in.Path]; !ok {
		return nil, domerr.New(domerr.CodeInternal,
			fmt.Sprintf("no fine-tune runner configured for the %s path", in.Path))
	}

	job, err := s.repo.Create(ctx, in)
	if err != nil {
		return nil, err
	}

	go func(id uuid.UUID) {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), fineTuneTimeout)
		defer cancel()
		if err := s.Execute(bg, id); err != nil {
			s.log.Error("finetune: run failed", "job_id", id, "err", err)
		}
	}(job.ID)

	return job, nil
}

// Get returns one job.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Job, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of a capability's fine-tune jobs.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Job, int, error) {
	if p.CapabilityID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "capability_id is required")
	}
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.List(ctx, p)
}

// ── pipeline ─────────────────────────────────────────────────────────────────

// Execute drives one job: resolve the training data, run the fine-tune through
// its path's runner, record the result + cost, and register the candidate model
// adapter. Exported so a test (and a future queue worker) can run it
// synchronously. A job already terminal is a no-op.
func (s *Service) Execute(ctx context.Context, jobID uuid.UUID) error {
	job, err := s.repo.GetByID(ctx, jobID)
	if err != nil {
		return err
	}
	if job.Status.IsTerminal() {
		return nil
	}

	runner, ok := s.runners[job.Path]
	if !ok {
		return s.fail(ctx, job, fmt.Errorf("no runner configured for the %s path", job.Path))
	}

	dataRef, err := s.trainingRef(ctx, job)
	if err != nil {
		return s.fail(ctx, job, err)
	}

	job.Status = StatusRunning
	if job, err = s.repo.Update(ctx, job); err != nil {
		return err
	}

	outcome, err := runner.Run(ctx, job, dataRef)
	// The cost is booked whether or not the run succeeded — a provider fine-tune
	// that failed partway still spent money, and the budget must reflect that.
	if outcome.CostUSD > 0 && s.cost != nil {
		s.cost.Record(ctx, job.OrgID, outcome.CostUSD)
	}
	job.CostUSD = outcome.CostUSD
	job.ProviderJobID = outcome.ProviderJobID
	if err != nil {
		return s.fail(ctx, job, err)
	}
	if strings.TrimSpace(outcome.ResultModelIdentifier) == "" {
		return s.fail(ctx, job, fmt.Errorf("runner returned no result model identifier"))
	}
	job.ResultModelIdentifier = outcome.ResultModelIdentifier
	job.ArtifactKey = outcome.ArtifactKey

	// Candidate → registry: materialize the fine-tuned model as a pinnable
	// adapter. The operator then pins + evaluates + activates it through the
	// existing generative flow, which is where the acceptance gate applies.
	if s.factory != nil {
		adapterID, cerr := s.factory.CreateCandidate(ctx, CandidateInput{
			OrgID:           job.OrgID,
			Name:            candidateName(job),
			Provider:        job.Provider,
			ModelIdentifier: job.ResultModelIdentifier,
			ArtifactKey:     job.ArtifactKey,
			CreatedBy:       job.CreatedBy,
		})
		if cerr != nil {
			return s.fail(ctx, job, fmt.Errorf("register candidate adapter: %w", cerr))
		}
		job.CandidateAdapterID = &adapterID
	}

	job.Status = StatusSucceeded
	if _, err := s.repo.Update(ctx, job); err != nil {
		return err
	}
	s.log.Info("finetune: job succeeded", "job_id", job.ID,
		"model", job.ResultModelIdentifier, "candidate_adapter_id", job.CandidateAdapterID)
	return nil
}

// trainingRef resolves the job's dataset version into the runner's data
// reference. With no DataSource wired the version id is passed through as the
// reference (the runner resolves it).
func (s *Service) trainingRef(ctx context.Context, job *Job) (string, error) {
	if s.data == nil {
		return job.DatasetVersionID.String(), nil
	}
	return s.data.TrainingRef(ctx, job.WorkspaceID, job.DatasetVersionID)
}

// candidateName derives a stable, human-readable adapter name for a fine-tune
// candidate: the base model plus a short job suffix, so two runs off the same
// base never collide.
func candidateName(job *Job) string {
	base := job.BaseModelIdentifier
	if base == "" {
		base = "model"
	}
	return fmt.Sprintf("%s-ft-%s", base, job.ID.String()[:8])
}

// fail records a run error against the job. The cause is returned; a failure to
// persist it is returned instead, since then nothing recorded what happened.
func (s *Service) fail(ctx context.Context, job *Job, cause error) error {
	job.Status = StatusFailed
	job.Error = cause.Error()
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := s.repo.Update(writeCtx, job); err != nil {
		s.log.Error("finetune: record failed job", "job_id", job.ID, "err", err)
		return err
	}
	return cause
}
