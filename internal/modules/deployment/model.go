// Package deployment implements the deployment service (P-060): it provisions
// an inference runtime for a published model version and manages the
// deployment lifecycle (create/start/stop/delete + health). API generation
// from the capability contract arrives in P-061; the real-time prediction path
// in P-062.
//
// MVP scope: production environment only, one deployment per (capability,
// environment). The provisioner is pluggable — the default in-process
// provisioner verifies the model artifact is loadable and tracks runtime
// state without spawning a separate process. See docs/14-model-deployment.md
// and docs/26-deployment-architecture.md.
package deployment

import (
	"time"

	"github.com/google/uuid"
)

// Environment scopes a deployment. MVP provisions production only; the other
// values are accepted by the schema for forward compatibility (P-080).
type Environment string

const (
	EnvProduction Environment = "production"
	EnvStaging    Environment = "staging"
	EnvDev        Environment = "dev"
)

// Status is where a deployment sits in its lifecycle. The MVP subset of the
// full lifecycle in docs/14: Created → Starting → Running → Stopped, with
// Failed for a provisioning error.
type Status string

const (
	StatusCreated  Status = "created"
	StatusStarting Status = "starting"
	StatusRunning  Status = "running"
	StatusStopped  Status = "stopped"
	StatusFailed   Status = "failed"
)

// Deployment is a running inference target: one published model version served
// for a capability in one environment behind a stable endpoint.
type Deployment struct {
	ID             uuid.UUID      `json:"id"`
	WorkspaceID    uuid.UUID      `json:"workspace_id"`
	CapabilityID   uuid.UUID      `json:"capability_id"`
	ModelVersionID uuid.UUID      `json:"model_version_id"`
	Environment    Environment    `json:"environment"`
	Status         Status         `json:"status"`
	Endpoint       string         `json:"endpoint"`
	RuntimeConfig  map[string]any `json:"runtime_config"`
	CreatedBy      *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// CreateInput is the validated input for creating a deployment. Environment
// defaults to production; RuntimeConfig is stored as-is for reprovisioning.
type CreateInput struct {
	CapabilityID   uuid.UUID
	ModelVersionID uuid.UUID
	Environment    Environment
	RuntimeConfig  map[string]any
	CreatedBy      *uuid.UUID
}

// createRecord is the resolved row the repository inserts, after the service
// has validated the model and derived the workspace and endpoint.
type createRecord struct {
	WorkspaceID    uuid.UUID
	CapabilityID   uuid.UUID
	ModelVersionID uuid.UUID
	Environment    Environment
	Status         Status
	Endpoint       string
	RuntimeConfig  map[string]any
	CreatedBy      *uuid.UUID
}

// ListParams controls pagination and optional filtering.
type ListParams struct {
	WorkspaceID  uuid.UUID
	CapabilityID uuid.UUID
	Environment  Environment
	Status       Status
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
