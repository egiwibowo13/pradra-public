package deployment

import (
	"context"
	"sync"
	"time"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ProvisionSpec is the resolved information the provisioner needs to bring a
// deployment's runtime up: the model artifact to load plus the identifying
// fields. The service fills this from the model version before provisioning.
type ProvisionSpec struct {
	ArtifactRef string
	Algorithm   string
}

// RuntimeInfo is what a provisioner reports after a successful Start.
type RuntimeInfo struct {
	StartedAt time.Time
}

// Health is the result of a runtime health check.
type Health struct {
	Healthy bool   `json:"healthy"`
	Status  string `json:"status"`
}

// Provisioner brings an inference runtime up and down for a deployment. The
// MVP ships an in-process implementation (LocalProvisioner); a container/
// process-spawning implementation slots in behind this interface later (P-080).
type Provisioner interface {
	// Start provisions the runtime and loads the model artifact. A non-nil
	// error means provisioning failed and the deployment is marked failed.
	Start(ctx context.Context, d *Deployment, spec ProvisionSpec) (RuntimeInfo, error)
	// Stop terminates the runtime and releases its resources. It is idempotent.
	Stop(ctx context.Context, d *Deployment) error
	// Health reports whether the runtime is up and serving.
	Health(ctx context.Context, d *Deployment) (Health, error)
}

// ArtifactChecker reports whether a model artifact exists in object storage.
// Implemented by an adapter over *storage.Client; nil disables the check so
// dev/test without storage still provisions.
type ArtifactChecker interface {
	Exists(ctx context.Context, key string) (bool, error)
}

// LocalProvisioner is the default in-process provisioner. It verifies the
// model artifact is present (a stand-in for "load model binary") and tracks
// which deployments are running in memory, returning healthy for those it has
// started. It spawns no external process — the shared Python runtime serves
// predictions in P-062.
type LocalProvisioner struct {
	artifacts ArtifactChecker

	mu      sync.Mutex
	running map[string]bool
}

// NewLocalProvisioner builds a LocalProvisioner. checker may be nil, in which
// case artifact verification is skipped.
func NewLocalProvisioner(checker ArtifactChecker) *LocalProvisioner {
	return &LocalProvisioner{artifacts: checker, running: map[string]bool{}}
}

// Start verifies the artifact exists (when a checker is wired) and marks the
// deployment's runtime as up.
func (p *LocalProvisioner) Start(ctx context.Context, d *Deployment, spec ProvisionSpec) (RuntimeInfo, error) {
	if spec.ArtifactRef == "" {
		return RuntimeInfo{}, domerr.New(domerr.CodeInvalidInput, "model version has no artifact to load")
	}
	if p.artifacts != nil {
		ok, err := p.artifacts.Exists(ctx, spec.ArtifactRef)
		if err != nil {
			return RuntimeInfo{}, domerr.Wrap(domerr.CodeInternal, "check model artifact", err)
		}
		if !ok {
			return RuntimeInfo{}, domerr.New(domerr.CodeInvalidInput,
				"model artifact not found in storage: "+spec.ArtifactRef)
		}
	}
	p.mu.Lock()
	p.running[d.ID.String()] = true
	p.mu.Unlock()
	return RuntimeInfo{StartedAt: time.Now().UTC()}, nil
}

// Stop marks the runtime down. It is safe to call for a deployment that was
// never started.
func (p *LocalProvisioner) Stop(ctx context.Context, d *Deployment) error {
	p.mu.Lock()
	delete(p.running, d.ID.String())
	p.mu.Unlock()
	return nil
}

// Health reports healthy when the deployment's runtime is up.
func (p *LocalProvisioner) Health(ctx context.Context, d *Deployment) (Health, error) {
	p.mu.Lock()
	up := p.running[d.ID.String()]
	p.mu.Unlock()
	if up {
		return Health{Healthy: true, Status: "ok"}, nil
	}
	return Health{Healthy: false, Status: "unavailable"}, nil
}
