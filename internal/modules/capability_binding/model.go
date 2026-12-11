// Package capability_binding implements the capability ↔ model version
// binding (P-022): exactly one active binding per capability, with set/get
// active and history. Until the model registry (P-052) lands, model_version_id
// is an opaque uuid reference to a candidate model — a stub binding as allowed
// by the plan.
//
// See docs/06-ai-capability.md, docs/07-ai-model.md, and
// plans/P-022-capability-model-binding.md.
package capability_binding

import (
	"time"

	"github.com/google/uuid"
)

// Binding ties a capability to a model version. Only one binding per capability
// is active at a time.
type Binding struct {
	ID             uuid.UUID  `json:"id"`
	CapabilityID   uuid.UUID  `json:"capability_id"`
	ModelVersionID uuid.UUID  `json:"model_version_id"`
	Active         bool       `json:"active"`
	Note           string     `json:"note"`
	Version        int        `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	UpdatedBy      *uuid.UUID `json:"updated_by,omitempty"`
}

// SetActiveInput is the validated input for activating a binding.
type SetActiveInput struct {
	CapabilityID   uuid.UUID
	ModelVersionID uuid.UUID
	Note           string
}
