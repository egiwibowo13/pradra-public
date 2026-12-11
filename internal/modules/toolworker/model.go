package toolworker

import (
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// PoolStatus is a pool's availability. A disabled pool refuses registration and
// dispatch but keeps its tools and their grants — the reversible off-switch.
type PoolStatus string

const (
	PoolActive   PoolStatus = "active"
	PoolDisabled PoolStatus = "disabled"
)

// Valid reports whether s is a known pool status.
func (s PoolStatus) Valid() bool { return s == PoolActive || s == PoolDisabled }

// Pool is one product's worker pool. Many worker processes may serve it; a job
// is claimed by whichever one polls first, never routed to a specific instance.
type Pool struct {
	ID          uuid.UUID  `json:"id"`
	OrgID       uuid.UUID  `json:"org_id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Status      PoolStatus `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	CreatedBy   *uuid.UUID `json:"created_by,omitempty"`
	UpdatedBy   *uuid.UUID `json:"updated_by,omitempty"`
}

// Worker is one connected process. Observability only.
type Worker struct {
	ID         uuid.UUID `json:"id"`
	PoolID     uuid.UUID `json:"pool_id"`
	InstanceID string    `json:"instance_id"`
	SDKVersion string    `json:"sdk_version"`
	ToolNames  []string  `json:"tool_names"`
	LastSeenAt time.Time `json:"last_seen_at"`
	CreatedAt  time.Time `json:"created_at"`
}

// JobStatus is where a queued call is in its life.
type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
)

// Terminal reports whether the job will not change again.
func (s JobStatus) Terminal() bool { return s == JobSucceeded || s == JobFailed }

// Job is one dispatched external tool call. A row exists only AFTER agenttool's
// four policy gates passed, so nothing here re-checks authorization.
type Job struct {
	ID       uuid.UUID `json:"id"`
	PoolID   uuid.UUID `json:"pool_id"`
	ToolID   uuid.UUID `json:"tool_id"`
	ToolName string    `json:"tool_name"`

	Args map[string]any `json:"args"`
	// Principal is the product's own end-user identity (P-200 D6): opaque to
	// Pradra, forwarded verbatim, and never visible to the model.
	Principal map[string]any `json:"principal,omitempty"`
	RunID     *uuid.UUID     `json:"run_id,omitempty"`

	Status      JobStatus `json:"status"`
	Attempt     int       `json:"attempt"`
	MaxAttempts int       `json:"max_attempts"`

	LeaseExpiresAt *time.Time `json:"lease_expires_at,omitempty"`
	ClaimedBy      string     `json:"claimed_by,omitempty"`

	Result map[string]any `json:"result,omitempty"`
	Error  string         `json:"error,omitempty"`

	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// PoolUpsertInput creates or updates a pool.
type PoolUpsertInput struct {
	OrgID       uuid.UUID
	Name        string
	Description string
	Status      PoolStatus
	ActorID     *uuid.UUID
}

// poolNameMax bounds the name a tool's backing_ref may carry.
const poolNameMax = 64

// Validate applies save-time checks.
func (in *PoolUpsertInput) Validate() error {
	var details []domerr.Detail
	name := strings.TrimSpace(in.Name)
	if name == "" {
		details = append(details, domerr.Detail{Field: "name", Issue: "is required"})
	}
	if len(name) > poolNameMax {
		details = append(details, domerr.Detail{Field: "name", Issue: "must be at most 64 characters"})
	}
	if in.Status == "" {
		in.Status = PoolActive
	}
	if !in.Status.Valid() {
		details = append(details, domerr.Detail{Field: "status", Issue: "must be active or disabled"})
	}
	if len(details) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid tool worker pool", details...)
	}
	in.Name = name
	return nil
}

// maxPrincipalBytes bounds the opaque blob. It rides every job row and every
// claim response, so an unbounded one would be a cheap way to bloat the queue.
const maxPrincipalBytes = 2048

// reservedPrincipalKeys are names the job payload already uses. Refusing them
// keeps a caller from shadowing a system field in the handler's context.
var reservedPrincipalKeys = []string{"job_id", "tool", "args", "run_id", "attempt"}

// ValidatePrincipal checks the caller-supplied blob's shape. Its CONTENTS are
// never interpreted — Pradra does not know what a tenant of the product is, and
// deliberately does not use this for its own authorization.
func ValidatePrincipal(p map[string]any, encodedLen int) error {
	if encodedLen > maxPrincipalBytes {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid principal",
			domerr.Detail{Field: "principal", Issue: "must encode to at most 2048 bytes"})
	}
	for k := range p {
		for _, reserved := range reservedPrincipalKeys {
			if strings.EqualFold(k, reserved) {
				return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid principal",
					domerr.Detail{Field: "principal." + k, Issue: "is a reserved key"})
			}
		}
	}
	return nil
}

// ClaimedJob is what a worker receives when it claims a job. It carries the
// principal so the handler can scope, and the job id so the handler can make
// its own writes idempotent.
type ClaimedJob struct {
	JobID     uuid.UUID      `json:"job_id"`
	Tool      string         `json:"tool"`
	Args      map[string]any `json:"args"`
	Principal map[string]any `json:"principal,omitempty"`
	RunID     *uuid.UUID     `json:"run_id,omitempty"`
	Attempt   int            `json:"attempt"`
	// LeaseExpiresAt tells the worker when to heartbeat by.
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
}
