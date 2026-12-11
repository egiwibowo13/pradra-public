// Package plugin implements the plugin system (P-122): an org-scoped registry
// that lets an organization extend Pradra Studio with its own algorithm,
// connector, metric, and transform code without forking the platform.
//
// A plugin is an OCI image (digest-pinned) plus a manifest. Plugins run
// out-of-process in the isolated plugin runtime — never inside the Go control
// plane and never inside the in-process feature-transform evaluator (the P-088
// rule: the expression grammar never grows plugin-defined functions). Each
// extension point has a dispatch seam wired in cmd/aiforge over the narrow,
// structural-typing ports declared here (dispatch.go), so the training,
// evaluation, feature_engineering, and dataset/connector modules stay decoupled
// from this one exactly like every other cross-module edge in the codebase.
//
// See docs/future/03-plugin-system.md and plans/P-122-plugin-system.md.
package plugin

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Type is the extension point a plugin plugs into. Exactly four; whitelisted.
type Type string

const (
	TypeAlgorithm Type = "algorithm"
	TypeConnector Type = "connector"
	TypeMetric    Type = "metric"
	TypeTransform Type = "transform"
)

// Valid reports whether t is a known plugin type.
func (t Type) Valid() bool {
	switch t {
	case TypeAlgorithm, TypeConnector, TypeMetric, TypeTransform:
		return true
	}
	return false
}

// Status is the lifecycle of a plugin (and of a plugin version).
//
//	Submitted → Validated → Enabled → Deprecated → Disabled
//
// Deprecated keeps existing references working but refuses new ones; Disabled
// stops all use. Enabling requires Validated first (a smoke invocation ran).
type Status string

const (
	StatusSubmitted  Status = "submitted"
	StatusValidated  Status = "validated"
	StatusEnabled    Status = "enabled"
	StatusDeprecated Status = "deprecated"
	StatusDisabled   Status = "disabled"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusSubmitted, StatusValidated, StatusEnabled, StatusDeprecated, StatusDisabled:
		return true
	}
	return false
}

// usable reports whether a plugin/version in this status may back a NEW
// reference (train a model, run a metric, bind a connector/transform).
// Deprecated is deliberately excluded — existing pins keep working, new ones do
// not. Enabled is the only usable state for a new reference.
func (s Status) usable() bool { return s == StatusEnabled }

// CanTransitionTo enforces the lifecycle graph. Validation and enablement are
// forward-only; deprecate/disable are reachable from any live state; a disabled
// plugin can be re-enabled only by re-validating (back to validated).
func (s Status) CanTransitionTo(next Status) bool {
	switch s {
	case StatusSubmitted:
		return next == StatusValidated || next == StatusDisabled
	case StatusValidated:
		return next == StatusEnabled || next == StatusDisabled
	case StatusEnabled:
		return next == StatusDeprecated || next == StatusDisabled
	case StatusDeprecated:
		return next == StatusEnabled || next == StatusDisabled
	case StatusDisabled:
		return next == StatusValidated
	}
	return false
}

// Plugin is one logical extension owned by an organization.
type Plugin struct {
	ID          uuid.UUID  `json:"id"`
	OrgID       uuid.UUID  `json:"org_id"`
	Type        Type       `json:"type"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Status      Status     `json:"status"`
	Certified   bool       `json:"certified"`
	CreatedBy   *uuid.UUID `json:"created_by,omitempty"`
	UpdatedBy   *uuid.UUID `json:"updated_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	// Versions is populated by Get; empty on list.
	Versions []*Version `json:"versions,omitempty"`
}

// Version is one immutable, digest-pinned release of a plugin.
type Version struct {
	ID               uuid.UUID  `json:"id"`
	PluginID         uuid.UUID  `json:"plugin_id"`
	Version          int        `json:"version"`
	ImageRef         string     `json:"image_ref"`
	ImageDigest      string     `json:"image_digest"`
	Manifest         Manifest   `json:"manifest"`
	InterfaceVersion string     `json:"interface_version"`
	Status           Status     `json:"status"`
	ValidatedAt      *time.Time `json:"validated_at,omitempty"`
	CreatedBy        *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// Grant records that a workspace of the owning org may use a plugin.
type Grant struct {
	ID          uuid.UUID  `json:"id"`
	PluginID    uuid.UUID  `json:"plugin_id"`
	WorkspaceID uuid.UUID  `json:"workspace_id"`
	CreatedBy   *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Manifest is the declared shape of a plugin version: what it is, which
// interface it implements, how to run it, and its resource envelope. It is
// stored verbatim as JSONB; the fields below are validated at registration.
type Manifest struct {
	Type             Type      `json:"type"`
	InterfaceVersion string    `json:"interface_version"`
	Entrypoint       []string  `json:"entrypoint"`
	Resources        Resources `json:"resources"`
	// ConfigKeys are required configuration keys the caller must supply at
	// invocation (validated present, values never logged).
	ConfigKeys []string `json:"config_keys,omitempty"`
	// Egress lists the network destinations a connector plugin needs. Egress is
	// denied by default; only these are allowed. Ignored for non-connector types
	// (which get no egress at all).
	Egress []string `json:"egress,omitempty"`
}

// Resources is the compute envelope requested by a plugin version. Values are
// capped by org quota at invocation time (the runner enforces the cap).
type Resources struct {
	CPU            string `json:"cpu,omitempty"`               // e.g. "500m"
	Memory         string `json:"memory,omitempty"`            // e.g. "512Mi"
	WallTimeSecMax int    `json:"wall_time_sec_max,omitempty"` // per-invocation kill
}

// digestRe pins an OCI content digest: sha256 + 64 lowercase hex. A mutable tag
// alone never matches — that is the whole point (Everything Versioned).
var digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// nameRe restricts plugin names to a safe, url/label-friendly token.
var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$`)

// interfaceVersions is the set of interface versions the platform currently
// supports per type: the current (N) and the previous (N-1). Anything older
// must re-certify. A plugin registering an unsupported interface is refused.
var interfaceVersions = map[Type][]string{
	TypeAlgorithm: {"algorithm/v1"},
	TypeConnector: {"connector/v1"},
	TypeMetric:    {"metric/v1"},
	TypeTransform: {"transform/v1"},
}

// supportsInterface reports whether the platform accepts iface for type t.
func supportsInterface(t Type, iface string) bool {
	for _, v := range interfaceVersions[t] {
		if v == iface {
			return true
		}
	}
	return false
}

// SupportedInterfaces returns the accepted interface versions for a type (for
// docs / FE hints).
func SupportedInterfaces(t Type) []string { return interfaceVersions[t] }

// ── inputs ───────────────────────────────────────────────────────────────────

// RegisterInput registers a new plugin (its first version is added separately,
// or via AddVersion right after).
type RegisterInput struct {
	OrgID       uuid.UUID
	Type        Type
	Name        string
	Description string
	ActorID     *uuid.UUID
}

// Normalize trims and lowercases identifying fields.
func (in *RegisterInput) Normalize() {
	in.Name = strings.ToLower(strings.TrimSpace(in.Name))
	in.Description = strings.TrimSpace(in.Description)
}

// Validate checks a register request.
func (in *RegisterInput) Validate() error {
	if in.OrgID == (uuid.UUID{}) {
		return domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	if !in.Type.Valid() {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid plugin type",
			domerr.Detail{Field: "type", Issue: "must be algorithm, connector, metric, or transform"})
	}
	if !nameRe.MatchString(in.Name) {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid plugin name",
			domerr.Detail{Field: "name", Issue: "must be 2-64 chars, lowercase alphanumeric and hyphens"})
	}
	return nil
}

// AddVersionInput registers a new immutable version of a plugin.
type AddVersionInput struct {
	PluginID         uuid.UUID
	ImageRef         string
	ImageDigest      string
	Manifest         Manifest
	InterfaceVersion string
	ActorID          *uuid.UUID
}

// Normalize trims image fields.
func (in *AddVersionInput) Normalize() {
	in.ImageRef = strings.TrimSpace(in.ImageRef)
	in.ImageDigest = strings.TrimSpace(strings.ToLower(in.ImageDigest))
	in.InterfaceVersion = strings.TrimSpace(in.InterfaceVersion)
}
