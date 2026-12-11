package finetune

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ── in-memory fakes ──────────────────────────────────────────────────────────

type memRepo struct {
	mu       sync.Mutex
	consents map[string]*Consent // key: org/provider
	jobs     map[uuid.UUID]*Job
}

func newMemRepo() *memRepo {
	return &memRepo{consents: map[string]*Consent{}, jobs: map[uuid.UUID]*Job{}}
}

func ckey(org uuid.UUID, provider string) string { return org.String() + "/" + provider }

func (r *memRepo) GrantConsent(_ context.Context, orgID uuid.UUID, provider, note string, by *uuid.UUID) (*Consent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.consents[ckey(orgID, provider)]; ok {
		return nil, domerr.New(domerr.CodeConflict, "consent already granted for this provider")
	}
	c := &Consent{ID: uuid.New(), OrgID: orgID, Provider: provider, Note: note, GrantedBy: by,
		CreatedAt: time.Now(), UpdatedAt: time.Now()}
	r.consents[ckey(orgID, provider)] = c
	return c, nil
}

func (r *memRepo) RevokeConsent(_ context.Context, orgID uuid.UUID, provider string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.consents[ckey(orgID, provider)]; !ok {
		return domerr.New(domerr.CodeNotFound, "no consent granted for this provider")
	}
	delete(r.consents, ckey(orgID, provider))
	return nil
}

func (r *memRepo) GetConsent(_ context.Context, orgID uuid.UUID, provider string) (*Consent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.consents[ckey(orgID, provider)]; ok {
		return c, nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "no consent granted for this provider")
}

func (r *memRepo) ListConsents(_ context.Context, orgID uuid.UUID) ([]*Consent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*Consent
	for _, c := range r.consents {
		if c.OrgID == orgID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *memRepo) Create(_ context.Context, in SubmitInput) (*Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j := &Job{
		ID: uuid.New(), OrgID: in.OrgID, WorkspaceID: in.WorkspaceID, CapabilityID: in.CapabilityID,
		Path: in.Path, Provider: in.providerValue(), BaseModelIdentifier: in.BaseModelIdentifier,
		DatasetVersionID: in.DatasetVersionID, Hyperparams: in.Hyperparams, Status: StatusPending,
		CreatedBy: in.CreatedBy, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	r.jobs[j.ID] = j
	return cloneJob(j), nil
}

func (r *memRepo) GetByID(_ context.Context, id uuid.UUID) (*Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.jobs[id]; ok {
		return cloneJob(j), nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "fine-tune job not found")
}

func (r *memRepo) List(_ context.Context, p ListParams) ([]*Job, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*Job
	for _, j := range r.jobs {
		if j.CapabilityID == p.CapabilityID {
			out = append(out, cloneJob(j))
		}
	}
	return out, len(out), nil
}

func (r *memRepo) Update(_ context.Context, j *Job) (*Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.jobs[j.ID]; !ok {
		return nil, domerr.New(domerr.CodeNotFound, "fine-tune job not found")
	}
	r.jobs[j.ID] = cloneJob(j)
	return cloneJob(j), nil
}

func cloneJob(j *Job) *Job {
	cp := *j
	return &cp
}

type fakeCaps struct{ ws uuid.UUID }

func (f fakeCaps) WorkspaceOf(context.Context, uuid.UUID) (uuid.UUID, error) { return f.ws, nil }

type fakeCost struct {
	checkErr error
	mu       sync.Mutex
	recorded float64
}

func (f *fakeCost) Check(context.Context, uuid.UUID) error { return f.checkErr }
func (f *fakeCost) Record(_ context.Context, _ uuid.UUID, cost float64) {
	f.mu.Lock()
	f.recorded += cost
	f.mu.Unlock()
}
func (f *fakeCost) total() float64 { f.mu.Lock(); defer f.mu.Unlock(); return f.recorded }

type fakeRunner struct {
	out Outcome
	err error
}

func (f fakeRunner) Run(context.Context, *Job, string) (Outcome, error) { return f.out, f.err }

type fakeFactory struct {
	id      uuid.UUID
	err     error
	mu      sync.Mutex
	lastIn  CandidateInput
	created bool
}

func (f *fakeFactory) CreateCandidate(_ context.Context, in CandidateInput) (uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastIn = in
	f.created = true
	return f.id, f.err
}

// waitTerminal polls a job to a terminal state, failing the test on timeout.
func waitTerminal(t *testing.T, s *Service, id uuid.UUID) *Job {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		j, err := s.Get(context.Background(), id)
		if err == nil && j.Status.IsTerminal() {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s did not reach a terminal state", id)
	return nil
}

func baseSubmit() SubmitInput {
	return SubmitInput{
		OrgID: uuid.New(), WorkspaceID: uuid.New(), CapabilityID: uuid.New(),
		Path: PathSelfHosted, BaseModelIdentifier: "llama-3-8b",
		DatasetVersionID: uuid.New(),
	}
}

func codeOf(t *testing.T, err error) domerr.Code {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	de := domerr.As(err)
	if de == nil {
		t.Fatalf("expected a domain error, got %v", err)
	}
	return de.Code
}

// ── consent ──────────────────────────────────────────────────────────────────

func TestGrantConsentRefusesSelfHosted(t *testing.T) {
	s := NewService(newMemRepo())
	_, err := s.GrantConsent(context.Background(), uuid.New(), "selfhosted", "", nil)
	if got := codeOf(t, err); got != domerr.CodeInvalidInput {
		t.Fatalf("want invalid_input, got %s", got)
	}
}

// ── submit gates ─────────────────────────────────────────────────────────────

func TestSubmitProviderWithoutConsentRejected(t *testing.T) {
	repo := newMemRepo()
	s := NewService(repo)
	s.SetRunner(PathProvider, fakeRunner{})

	in := baseSubmit()
	in.Path = PathProvider
	in.Provider = "openai"
	_, err := s.Submit(context.Background(), in)
	if got := codeOf(t, err); got != domerr.CodeForbidden {
		t.Fatalf("provider submit without consent: want forbidden, got %s", got)
	}
}

func TestSubmitProviderWithConsentPasses(t *testing.T) {
	repo := newMemRepo()
	s := NewService(repo)
	s.SetRunner(PathProvider, fakeRunner{out: Outcome{ResultModelIdentifier: "ft:openai:abc"}})

	in := baseSubmit()
	in.Path = PathProvider
	in.Provider = "openai"
	if _, err := s.GrantConsent(context.Background(), in.OrgID, "openai", "signed DPA", nil); err != nil {
		t.Fatalf("grant consent: %v", err)
	}
	job, err := s.Submit(context.Background(), in)
	if err != nil {
		t.Fatalf("submit with consent: %v", err)
	}
	if job.Status != StatusPending {
		t.Fatalf("want pending on submit, got %s", job.Status)
	}
	done := waitTerminal(t, s, job.ID)
	if done.Status != StatusSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", done.Status, done.Error)
	}
}

func TestSubmitBudgetExhaustedRejected(t *testing.T) {
	s := NewService(newMemRepo())
	s.SetRunner(PathSelfHosted, fakeRunner{})
	s.SetCostGuard(&fakeCost{checkErr: domerr.New(domerr.CodeRateLimited, "org budget exhausted")})

	_, err := s.Submit(context.Background(), baseSubmit())
	if got := codeOf(t, err); got != domerr.CodeRateLimited {
		t.Fatalf("want rate_limited, got %s", got)
	}
}

func TestSubmitTenantMismatchRejected(t *testing.T) {
	s := NewService(newMemRepo())
	s.SetRunner(PathSelfHosted, fakeRunner{})
	s.SetCapabilitySource(fakeCaps{ws: uuid.New()}) // some other workspace

	_, err := s.Submit(context.Background(), baseSubmit())
	if got := codeOf(t, err); got != domerr.CodeNotFound {
		t.Fatalf("want not_found for cross-workspace capability, got %s", got)
	}
}

func TestSubmitUnconfiguredPathRejected(t *testing.T) {
	s := NewService(newMemRepo()) // no runners registered
	_, err := s.Submit(context.Background(), baseSubmit())
	if got := codeOf(t, err); got != domerr.CodeInternal {
		t.Fatalf("want internal (no runner), got %s", got)
	}
}

// ── pipeline (Execute) ───────────────────────────────────────────────────────

func TestExecuteSuccessRegistersCandidateAndBooksCost(t *testing.T) {
	repo := newMemRepo()
	s := NewService(repo)
	cost := &fakeCost{}
	factory := &fakeFactory{id: uuid.New()}
	s.SetCostGuard(cost)
	s.SetCandidateFactory(factory)
	s.SetRunner(PathSelfHosted, fakeRunner{out: Outcome{
		ResultModelIdentifier: "s3://weights/ft.bin", ArtifactKey: "weights/ft.bin", CostUSD: 4.25,
	}})

	in := baseSubmit()
	job, err := repo.Create(context.Background(), in)
	if err != nil {
		t.Fatalf("seed job: %v", err)
	}
	if err := s.Execute(context.Background(), job.ID); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got, _ := s.Get(context.Background(), job.ID)
	if got.Status != StatusSucceeded {
		t.Fatalf("want succeeded, got %s", got.Status)
	}
	if got.CandidateAdapterID == nil || *got.CandidateAdapterID != factory.id {
		t.Fatalf("candidate adapter not registered: %v", got.CandidateAdapterID)
	}
	if got.ResultModelIdentifier != "s3://weights/ft.bin" || got.ArtifactKey != "weights/ft.bin" {
		t.Fatalf("result model/artifact not recorded: %+v", got)
	}
	if cost.total() != 4.25 {
		t.Fatalf("cost not booked: %v", cost.total())
	}
	if !factory.created {
		t.Fatal("candidate factory not called")
	}
}

func TestExecuteRunnerFailureRecordsCostAndFails(t *testing.T) {
	repo := newMemRepo()
	s := NewService(repo)
	cost := &fakeCost{}
	s.SetCostGuard(cost)
	// A provider job that spent money then failed: cost must still be booked.
	s.SetRunner(PathSelfHosted, fakeRunner{out: Outcome{CostUSD: 1.5}, err: errors.New("gpu OOM")})

	job, _ := repo.Create(context.Background(), baseSubmit())
	err := s.Execute(context.Background(), job.ID)
	if err == nil {
		t.Fatal("expected execute error")
	}
	got, _ := s.Get(context.Background(), job.ID)
	if got.Status != StatusFailed {
		t.Fatalf("want failed, got %s", got.Status)
	}
	if got.Error == "" {
		t.Fatal("failure reason not recorded")
	}
	if cost.total() != 1.5 {
		t.Fatalf("failed-run cost not booked: %v", cost.total())
	}
}

func TestExecuteEmptyResultModelFails(t *testing.T) {
	repo := newMemRepo()
	s := NewService(repo)
	s.SetRunner(PathSelfHosted, fakeRunner{out: Outcome{ResultModelIdentifier: "  "}})

	job, _ := repo.Create(context.Background(), baseSubmit())
	if err := s.Execute(context.Background(), job.ID); err == nil {
		t.Fatal("expected failure on empty result model identifier")
	}
	got, _ := s.Get(context.Background(), job.ID)
	if got.Status != StatusFailed {
		t.Fatalf("want failed, got %s", got.Status)
	}
}
