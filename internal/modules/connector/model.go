package connector

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Type is the external source kind a connector talks to.
type Type string

const (
	TypePostgres Type = "postgres"
	TypeMySQL    Type = "mysql"
	TypeS3       Type = "s3"
	// TypePlugin is a connector backed by a connector plugin (P-122): the pull is
	// performed by user code in the isolated plugin runtime, not a built-in
	// adapter. config.plugin_name/plugin_version select the plugin.
	TypePlugin Type = "plugin"
)

// Valid reports whether t is a known connector type.
func (t Type) Valid() bool {
	switch t {
	case TypePostgres, TypeMySQL, TypeS3, TypePlugin:
		return true
	}
	return false
}

// IsSQL reports whether the type is a relational database pulled over SQL.
func (t Type) IsSQL() bool { return t == TypePostgres || t == TypeMySQL }

// Status is a connector's lifecycle state.
type Status string

const (
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
)

// SourceConfig is the union of non-secret connection settings across all
// adapter types. Only the fields relevant to a connector's type are populated;
// validation is per-type in ValidateConfig.
type SourceConfig struct {
	// SQL sources (postgres, mysql).
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Database string `json:"database,omitempty"`
	SSLMode  string `json:"sslmode,omitempty"`
	Schema   string `json:"schema,omitempty"`
	Table    string `json:"table,omitempty"`
	// Query, when set, replaces the generated "SELECT * FROM table". It is raw
	// SQL run against the source with the connector's own credentials — the same
	// access the operator configuring it already has — so it is trusted, unlike
	// Table/Schema which are quoted as identifiers.
	Query string `json:"query,omitempty"`

	// S3 source.
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	ObjectKey string `json:"object_key,omitempty"`
	UseSSL    bool   `json:"use_ssl,omitempty"`

	// Plugin source (TypePlugin). PluginName/PluginVersion select the connector
	// plugin (version 0 = highest enabled); PluginParams is the non-secret config
	// handed to it. Secrets travel via the connector's Credential, not here.
	PluginName    string            `json:"plugin_name,omitempty"`
	PluginVersion int               `json:"plugin_version,omitempty"`
	PluginParams  map[string]string `json:"plugin_params,omitempty"`
}

// Credential is the secret half of a connection, sealed at rest and decrypted
// only to reach the external system at sync time. It is never serialized into
// an API response or an audit event.
type Credential struct {
	Username  string `json:"username,omitempty"`   // SQL
	Password  string `json:"password,omitempty"`   // SQL
	AccessKey string `json:"access_key,omitempty"` // S3
	SecretKey string `json:"secret_key,omitempty"` // S3
}

// IsZero reports whether no secret material is present.
func (c Credential) IsZero() bool {
	return c.Username == "" && c.Password == "" && c.AccessKey == "" && c.SecretKey == ""
}

// Connector is a registered external source that feeds one dataset family.
//
// Durations are seconds in both JSON and Go; the repository converts to and
// from Postgres interval. The secret is never a field here — it is sealed in
// the DB and surfaced only through the adapter at sync time.
type Connector struct {
	ID          uuid.UUID `json:"id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Type        Type      `json:"type"`

	Config        SourceConfig      `json:"config"`
	SchemaMapping map[string]string `json:"schema_mapping"`
	// HasSecret tells a client whether a credential is stored, without ever
	// revealing it. True when either secret_ciphertext or secret_id is set.
	HasSecret bool `json:"has_secret"`
	// SecretID references a central secret store (P-148) entry of type
	// db_credential (SQL types) or s3_credential (S3). When set, it is the
	// primary credential source at sync time; secret_ciphertext stays as the
	// additive inline fallback.
	SecretID *uuid.UUID `json:"secret_id,omitempty"`

	DatasetName     string     `json:"dataset_name"`
	TargetDatasetID *uuid.UUID `json:"target_dataset_id,omitempty"`

	Enabled                 bool       `json:"enabled"`
	ScheduleIntervalSeconds *int64     `json:"schedule_interval_seconds,omitempty"`
	NextSyncAt              *time.Time `json:"next_sync_at,omitempty"`

	LastSyncAt     *time.Time `json:"last_sync_at,omitempty"`
	LastSyncStatus string     `json:"last_sync_status,omitempty"`

	Status    Status     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
}

// ScheduleInterval returns the schedule interval as a duration and whether one
// is configured.
func (c Connector) ScheduleInterval() (time.Duration, bool) {
	if c.ScheduleIntervalSeconds == nil || *c.ScheduleIntervalSeconds <= 0 {
		return 0, false
	}
	return time.Duration(*c.ScheduleIntervalSeconds) * time.Second, true
}

// SyncTrigger is what caused an ingest run.
type SyncTrigger string

const (
	SyncTriggerManual   SyncTrigger = "manual"
	SyncTriggerSchedule SyncTrigger = "schedule"
)

// Valid reports whether t is a known sync trigger.
func (t SyncTrigger) Valid() bool {
	return t == SyncTriggerManual || t == SyncTriggerSchedule
}

// SyncStatus is where an ingest run sits.
type SyncStatus string

const (
	SyncPending   SyncStatus = "pending"
	SyncRunning   SyncStatus = "running"
	SyncSucceeded SyncStatus = "succeeded"
	SyncFailed    SyncStatus = "failed"
)

// Sync is one ingest run: a pull from the source that, on success, produced one
// dataset version. Failed runs are kept as the audit trail (docs/08).
type Sync struct {
	ID          uuid.UUID `json:"id"`
	ConnectorID uuid.UUID `json:"connector_id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`

	Trigger SyncTrigger `json:"trigger"`
	Status  SyncStatus  `json:"status"`

	DatasetID        *uuid.UUID `json:"dataset_id,omitempty"`
	DatasetVersionID *uuid.UUID `json:"dataset_version_id,omitempty"`
	RowCount         int64      `json:"row_count"`
	Error            string     `json:"error,omitempty"`

	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// UpsertInput is the validated input for creating or replacing a connector.
// A nil Secret leaves an existing connector's stored secret untouched on
// update; on create it means the source needs no credential.
type UpsertInput struct {
	WorkspaceID   uuid.UUID
	Name          string
	Description   string
	Type          Type
	Config        SourceConfig
	SchemaMapping map[string]string
	Secret        *Credential
	// SecretID, when set, references a central secret store (P-148) entry
	// instead of an inline credential. It takes priority over Secret; when
	// both are present, Secret is ignored.
	SecretID                *uuid.UUID
	DatasetName             string
	Enabled                 bool
	ScheduleIntervalSeconds *int64
	CreatedBy               *uuid.UUID
}

// Normalize trims and applies defaults.
func (in *UpsertInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.DatasetName = strings.TrimSpace(in.DatasetName)
	if in.DatasetName == "" {
		in.DatasetName = in.Name
	}
	if in.Type.IsSQL() && in.Config.Port == 0 {
		switch in.Type {
		case TypePostgres:
			in.Config.Port = 5432
		case TypeMySQL:
			in.Config.Port = 3306
		}
	}
	if in.Type == TypePostgres && in.Config.SSLMode == "" {
		in.Config.SSLMode = "disable"
	}
	if in.SchemaMapping == nil {
		in.SchemaMapping = map[string]string{}
	}
}

// Validate checks required fields per connector type. It is called after
// Normalize.
func (in UpsertInput) Validate() error {
	if in.Name == "" {
		return fmt.Errorf("name is required")
	}
	if len(in.Name) > 128 {
		return fmt.Errorf("name must be at most 128 characters")
	}
	if !in.Type.Valid() {
		return fmt.Errorf("invalid connector type %q", in.Type)
	}
	if in.ScheduleIntervalSeconds != nil && *in.ScheduleIntervalSeconds <= 0 {
		return fmt.Errorf("schedule_interval_seconds must be positive when set")
	}
	// A plugin connector's credentials travel inline (forwarded to the plugin as
	// config); the central secret store (P-148) is not wired for plugin type yet.
	if in.Type == TypePlugin && in.SecretID != nil {
		return fmt.Errorf("secret_id is not supported for plugin connectors; use inline credentials")
	}
	if in.Enabled && in.ScheduleIntervalSeconds == nil {
		return fmt.Errorf("a schedule interval is required to enable scheduled sync")
	}
	return ValidateConfig(in.Type, in.Config)
}

// ValidateConfig checks the per-type connection config. Identifier fields
// (schema, table) are checked here so a malformed identifier is rejected at
// save time rather than producing a broken query at sync time.
func ValidateConfig(t Type, c SourceConfig) error {
	switch t {
	case TypePostgres, TypeMySQL:
		if c.Host == "" {
			return fmt.Errorf("config.host is required")
		}
		if c.Database == "" {
			return fmt.Errorf("config.database is required")
		}
		if c.Query == "" && c.Table == "" {
			return fmt.Errorf("config.table or config.query is required")
		}
		if c.Table != "" && !isSafeIdentifier(c.Table) {
			return fmt.Errorf("config.table is not a valid identifier")
		}
		if c.Schema != "" && !isSafeIdentifier(c.Schema) {
			return fmt.Errorf("config.schema is not a valid identifier")
		}
	case TypeS3:
		if c.Bucket == "" {
			return fmt.Errorf("config.bucket is required")
		}
		if c.ObjectKey == "" {
			return fmt.Errorf("config.object_key is required")
		}
	case TypePlugin:
		if c.PluginName == "" {
			return fmt.Errorf("config.plugin_name is required")
		}
		if c.PluginVersion < 0 {
			return fmt.Errorf("config.plugin_version must be >= 0")
		}
	default:
		return fmt.Errorf("invalid connector type %q", t)
	}
	return nil
}

// isSafeIdentifier permits only letters, digits, and underscore. It is the
// gate that lets Table/Schema be interpolated into a query after quoting; the
// quoting stops delimiter injection, this stops anything exotic reaching it.
func isSafeIdentifier(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			continue
		}
		return false
	}
	return true
}

// ListParams paginates a workspace's connectors.
type ListParams struct {
	WorkspaceID uuid.UUID
	Page        int
	PageSize    int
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

// SyncListParams paginates a connector's ingest history.
type SyncListParams struct {
	ConnectorID uuid.UUID
	Page        int
	PageSize    int
}

// Normalize applies defaults and clamps bounds.
func (p *SyncListParams) Normalize() {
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
func (p SyncListParams) Offset() int { return (p.Page - 1) * p.PageSize }
