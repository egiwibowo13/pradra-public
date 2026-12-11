package prediction

import (
	"context"
	"sort"
	"sync"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// CapabilitySource resolves a capability and its input/output contract.
// Implemented by *ai_capability.Service.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// registry is the in-memory table of live prediction routes, keyed by
// capability. It is safe for concurrent use. The table is ephemeral: like the
// in-process deployment runtime (P-060), routes are re-registered when
// deployments start, not persisted across a restart.
type registry struct {
	caps CapabilitySource

	mu     sync.RWMutex
	routes map[uuid.UUID]Route
}

func newRegistry(caps CapabilitySource) *registry {
	return &registry{caps: caps, routes: map[uuid.UUID]Route{}}
}

// register resolves the capability contract and adds (or refreshes) its route.
func (r *registry) register(ctx context.Context, capabilityID, deploymentID uuid.UUID, endpoint, artifactRef string) error {
	if r.caps == nil {
		return domerr.New(domerr.CodeInternal, "capability lookup not configured")
	}
	cap, err := r.caps.Get(ctx, capabilityID)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.routes[capabilityID] = Route{
		CapabilityID: capabilityID,
		DeploymentID: deploymentID,
		Endpoint:     endpoint,
		Type:         cap.Type,
		InputSchema:  cap.InputSchema,
		OutputSchema: cap.OutputSchema,
		ArtifactRef:  artifactRef,
	}
	r.mu.Unlock()
	return nil
}

// deregister removes a capability's route. It is idempotent.
func (r *registry) deregister(capabilityID uuid.UUID) {
	r.mu.Lock()
	delete(r.routes, capabilityID)
	r.mu.Unlock()
}

// lookup returns the route for a capability and whether it is live.
func (r *registry) lookup(capabilityID uuid.UUID) (Route, bool) {
	r.mu.RLock()
	rt, ok := r.routes[capabilityID]
	r.mu.RUnlock()
	return rt, ok
}

// list returns the live routes, ordered by endpoint for stable output.
func (r *registry) list() []Route {
	r.mu.RLock()
	out := make([]Route, 0, len(r.routes))
	for _, rt := range r.routes {
		out = append(out, rt)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Endpoint < out[j].Endpoint })
	return out
}
