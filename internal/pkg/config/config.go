// Package config loads AIForge application configuration from environment
// variables. It is the single source of truth for runtime settings consumed
// by cmd/aiforge and internal modules.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration for the AIForge process.
type Config struct {
	// HTTPAddr is the address the HTTP server listens on.
	HTTPAddr string

	// LogLevel controls structured log verbosity (debug, info, warn, error).
	LogLevel string

	// ShutdownTimeout is the maximum time to wait for in-flight requests
	// during graceful shutdown.
	ShutdownTimeout time.Duration

	// DatabaseDSN is the PostgreSQL connection string. Empty until P-003.
	DatabaseDSN string

	// RedisAddr is the Redis address. Empty until needed.
	RedisAddr string

	// OTelEndpoint is the OTLP/HTTP trace collector endpoint (host:port).
	// Empty disables tracing (no-op provider).
	OTelEndpoint string

	// OTelSampleRatio is the [0,1] trace sampling ratio.
	OTelSampleRatio float64

	// JWTSecret is the HMAC signing secret for access/refresh JWTs (P-012).
	JWTSecret string

	// AccessTokenTTL is the access-token lifetime.
	AccessTokenTTL time.Duration

	// RefreshTokenTTL is the refresh-token lifetime.
	RefreshTokenTTL time.Duration

	// Storage settings for the S3-compatible object storage backend (P-030).
	// Empty Endpoint/AccessKey disables storage-backed features; modules that
	// require storage will return a clear error when invoked.
	StorageEndpoint  string
	StorageAccessKey string
	StorageSecretKey string
	StorageBucket    string
	StorageRegion    string
	StorageUseSSL    bool

	// DatasetUploadMaxMB is the maximum accepted CSV upload size in megabytes.
	DatasetUploadMaxMB int

	// NATSURL is the NATS server URL for the training job queue (P-040). Empty
	// disables the broker; jobs are still recorded and an in-process worker is
	// used so the control plane remains functional in dev/tests.
	NATSURL string

	// TrainingWorkerEnabled controls whether the control plane runs an in-process
	// training worker. Disable in deployments that run a separate worker pool.
	TrainingWorkerEnabled bool

	// TrainingRuntimeURL is the base URL of the Python training runtime (P-041).
	// Empty keeps the in-process noop executor (jobs succeed with a placeholder).
	TrainingRuntimeURL string

	// BatchPredictionWorkerEnabled controls whether the control plane runs an
	// in-process batch prediction worker (P-081). Disable it to run batch
	// scoring on a pool separate from real-time serving capacity (docs/15).
	BatchPredictionWorkerEnabled bool

	// BatchInputMaxMB is the maximum accepted batch input upload in megabytes.
	BatchInputMaxMB int

	// RAG* are the knowledge retrieval budgets (P-203). They tune how much of a
	// document reaches the model; they never widen WHICH document, which is
	// fixed by the pinned (source, version) and the tenant scope.
	//
	// RAGSearchLimit is how many seed chunks each retrieval pass fetches.
	RAGSearchLimit int
	// RAGContextWindow is how many neighbour chunks are pulled either side of a
	// seed, so a procedure comes back whole instead of as its middle step.
	RAGContextWindow int
	// RAGMaxContextChunks caps the chunks that reach the model after expansion.
	RAGMaxContextChunks int
	// RAGComprehensiveWindow / RAGComprehensiveMaxChunks are the wider pair used
	// when the caller asks for a whole procedure rather than a single fact.
	RAGComprehensiveWindow    int
	RAGComprehensiveMaxChunks int

	// PredictionHistoryRetention is how long served-prediction records are kept
	// before the retention sweep prunes them (P-063).
	PredictionHistoryRetention time.Duration

	// PredictionHistoryCleanupInterval is how often the retention sweep runs.
	PredictionHistoryCleanupInterval time.Duration

	// PredictionHistoryBuffer is the async history writer's channel capacity;
	// events are dropped when it is full so prediction latency is unaffected.
	PredictionHistoryBuffer int

	// DriftInterval is how often the drift scheduler evaluates every running
	// deployment (P-082). Zero disables the scheduler; the manual
	// POST /deployments/{id}/drift-runs trigger keeps working either way.
	DriftInterval time.Duration

	// DriftWindow is the trailing span of prediction history each drift run
	// compares against the training baseline.
	DriftWindow time.Duration

	// DriftMinSamples is the fewest succeeded predictions a window must hold
	// before drift is computed; below it the run is recorded as skipped rather
	// than alerting on a PSI derived from a handful of rows.
	DriftMinSamples int

	// RetrainingSweepInterval is how often armed schedules and drift triggers
	// are checked (P-083). Zero disables the sweep; the manual trigger and the
	// approval endpoints keep working either way.
	RetrainingSweepInterval time.Duration

	// ConnectorSecretKey is a base64-encoded 32-byte AES key used to encrypt
	// connector connection secrets at rest (P-085). Empty disables secret
	// storage: connectors that need a credential are refused at create time
	// rather than persisting the password in the clear.
	ConnectorSecretKey string

	// ModelAdapterSecretKey is a base64-encoded 32-byte AES key used to encrypt
	// LLM provider API keys at rest (P-140). Empty disables secret storage:
	// closed-provider adapters are refused at create time rather than persisting
	// the API key in the clear. Kept separate from ConnectorSecretKey so the two
	// secret domains can be rotated independently.
	ModelAdapterSecretKey string

	// SecretStoreKey is a base64-encoded 32-byte AES key used to encrypt the
	// central secret store (P-148) — named, reusable secrets that model
	// adapters and connectors can reference by id instead of each carrying
	// their own inline credential. Empty disables the store: creating a
	// secret is refused rather than persisted in the clear. Kept separate
	// from ConnectorSecretKey/ModelAdapterSecretKey, which keep sealing each
	// module's own inline (additive/BC) path.
	SecretStoreKey string

	// ConnectorSyncInterval is how often armed connector schedules are checked
	// (P-085). Zero disables the sweep; the manual POST /connectors/{id}/sync
	// trigger keeps working either way.
	ConnectorSyncInterval time.Duration

	// WorkflowWorkerEnabled controls whether the control plane subscribes the
	// workflow run executor to the queue (P-121). When off, runs are recorded
	// but never dispatched (or, with no broker, run inline in-process).
	WorkflowWorkerEnabled bool

	// WorkflowSweepInterval is how often armed workflow schedules fire and parked
	// approvals past their TTL are expired (P-121). Zero disables the sweep; the
	// manual POST /workflows/{id}/runs trigger keeps working either way.
	WorkflowSweepInterval time.Duration

	// Session* are the conversation replay budget and retention windows (P-204).
	// Chat history is the fastest-growing and most PII-dense data on the platform,
	// so the retention windows are configuration from day one, not a later patch.
	//
	// SessionMaxContextMessages / SessionMaxContextChars are applied TOGETHER:
	// either one alone fails in the opposite direction (a message cap alone lets
	// cost explode once turns carry large tool digests; a character cap alone can
	// truncate a long conversation to nothing).
	SessionMaxContextMessages int
	SessionMaxContextChars    int
	// SessionMinContextMessages is replayed regardless of the character budget —
	// without the floor, one oversized turn would make the conversation silently
	// stateless again.
	SessionMinContextMessages int

	// SessionDigestRetention is how long a turn's tool digest stays replayable.
	// It is the shortest window on purpose: the digest is the bulkiest and most
	// PII-dense part of a transcript and is useless once the topic has moved on.
	SessionDigestRetention time.Duration
	// SessionIdleRetention is how long a session with no new turns survives
	// before it is soft-deleted (recoverable).
	SessionIdleRetention time.Duration
	// SessionPurgeAfter is how long a soft-deleted session survives before it is
	// hard-deleted. Purging a conversation never deletes an agent run's trace.
	SessionPurgeAfter time.Duration
	// SessionRetentionInterval is how often the sweep runs. Zero disables it.
	SessionRetentionInterval time.Duration
	// SessionRetentionBatch bounds the rows one retention statement touches, so a
	// large backlog drains in steps instead of holding a long lock on the table
	// the serving path reads.
	SessionRetentionBatch int

	// PrometheusURL is the base URL of the Prometheus HTTP API (P-070/P-108).
	// Empty disables the monitoring metrics endpoints (clear 503, not a crash).
	PrometheusURL string

	// AlertmanagerURL is the base URL of the Alertmanager v2 API (P-072/P-108).
	// Empty disables the monitoring alert-list endpoints.
	AlertmanagerURL string

	// GrafanaURL is the base URL of the Grafana instance, used to build a
	// deep link from the UI into the P-071 operational dashboard. Empty
	// omits the link rather than pointing at a dead host.
	GrafanaURL string

	// GrafanaDashboardUID is the provisioned dashboard the deep link points
	// at (see observability/dashboards/prediction-operational.json, P-071).
	GrafanaDashboardUID string

	// FrontendURL is the base URL of the web SPA, used to build the
	// password-reset link emailed to the user (P-017): "{FrontendURL}/reset-password?token=...".
	FrontendURL string

	// PasswordResetTokenTTL is how long a forgot-password token stays valid
	// before it must be re-requested (P-017).
	PasswordResetTokenTTL time.Duration

	// EmailVerificationTokenTTL is how long an email-verification token stays
	// valid before it must be re-requested (P-019). Longer than the reset TTL
	// since a new user typically checks their inbox later.
	EmailVerificationTokenTTL time.Duration

	// SMTP* configure the outbound-email relay used to deliver verification and
	// password-reset links (P-017/P-019). When SMTPHost is empty the app falls
	// back to the log-only sender (links appear in the log, never delivered).
	// Port 587 (STARTTLS submission) is the default; implicit-TLS 465 is not
	// supported. SMTPFrom is the envelope + header From address.
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	SMTPFrom     string
	// SMTPAllowInsecure permits PLAIN auth over a plaintext connection when the
	// relay offers no TLS (e.g. RuangMail transactional port 2525). Off by
	// default; sends credentials un-encrypted when enabled.
	SMTPAllowInsecure bool

	// SocialLoginEnabled is the master toggle for "Sign in with Google" (P-016).
	// When false the social-login routes 404 and the FE hides the button.
	SocialLoginEnabled bool

	// GoogleOAuth* are the OAuth2 client credentials + registered redirect URL
	// (a route of the SPA) for social login (P-016). Required when
	// SocialLoginEnabled is true; validated fail-fast at boot.
	GoogleOAuthClientID     string
	GoogleOAuthClientSecret string
	GoogleOAuthRedirectURL  string
}

// Load reads configuration from environment variables, applying defaults
// when an env var is unset.
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:              envString("AIFORGE_HTTP_ADDR", ":8080"),
		LogLevel:              envString("AIFORGE_LOG_LEVEL", "info"),
		ShutdownTimeout:       envDuration("AIFORGE_SHUTDOWN_TIMEOUT", 15*time.Second),
		DatabaseDSN:           os.Getenv("AIFORGE_DB_DSN"),
		RedisAddr:             os.Getenv("AIFORGE_REDIS_ADDR"),
		OTelEndpoint:          os.Getenv("AIFORGE_OTEL_EXPORTER_OTLP_ENDPOINT"),
		OTelSampleRatio:       envFloat("AIFORGE_OTEL_SAMPLE_RATIO", 1.0),
		JWTSecret:             envString("AIFORGE_JWT_SECRET", "dev-secret-change-me"),
		AccessTokenTTL:        envDuration("AIFORGE_ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:       envDuration("AIFORGE_REFRESH_TOKEN_TTL", 7*24*time.Hour),
		StorageEndpoint:       os.Getenv("AIFORGE_STORAGE_ENDPOINT"),
		StorageAccessKey:      os.Getenv("AIFORGE_STORAGE_ACCESS_KEY"),
		StorageSecretKey:      os.Getenv("AIFORGE_STORAGE_SECRET_KEY"),
		StorageBucket:         envString("AIFORGE_STORAGE_BUCKET", "aiforge"),
		StorageRegion:         envString("AIFORGE_STORAGE_REGION", "us-east-1"),
		StorageUseSSL:         envBool("AIFORGE_STORAGE_USE_SSL", false),
		DatasetUploadMaxMB:    envInt("AIFORGE_DATASET_UPLOAD_MAX_MB", 512),
		NATSURL:               os.Getenv("AIFORGE_NATS_URL"),
		TrainingWorkerEnabled: envBool("AIFORGE_TRAINING_WORKER_ENABLED", true),
		TrainingRuntimeURL:    os.Getenv("AIFORGE_TRAINING_RUNTIME_URL"),

		BatchPredictionWorkerEnabled: envBool("AIFORGE_BATCH_PREDICTION_WORKER_ENABLED", true),
		BatchInputMaxMB:              envInt("AIFORGE_BATCH_INPUT_MAX_MB", 1024),

		RAGSearchLimit:            envInt("AIFORGE_RAG_SEARCH_LIMIT", 8),
		RAGContextWindow:          envInt("AIFORGE_RAG_CONTEXT_WINDOW", 1),
		RAGMaxContextChunks:       envInt("AIFORGE_RAG_MAX_CONTEXT_CHUNKS", 12),
		RAGComprehensiveWindow:    envInt("AIFORGE_RAG_COMPREHENSIVE_WINDOW", 3),
		RAGComprehensiveMaxChunks: envInt("AIFORGE_RAG_COMPREHENSIVE_MAX_CHUNKS", 30),

		PredictionHistoryRetention:       envDuration("AIFORGE_PREDICTION_HISTORY_RETENTION", 30*24*time.Hour),
		PredictionHistoryCleanupInterval: envDuration("AIFORGE_PREDICTION_HISTORY_CLEANUP_INTERVAL", time.Hour),
		PredictionHistoryBuffer:          envInt("AIFORGE_PREDICTION_HISTORY_BUFFER", 1024),

		RetrainingSweepInterval: envDuration("AIFORGE_RETRAINING_SWEEP_INTERVAL", 5*time.Minute),

		ConnectorSecretKey:    os.Getenv("AIFORGE_CONNECTOR_SECRET_KEY"),
		ConnectorSyncInterval: envDuration("AIFORGE_CONNECTOR_SYNC_INTERVAL", 5*time.Minute),

		ModelAdapterSecretKey: os.Getenv("AIFORGE_MODEL_ADAPTER_SECRET_KEY"),

		SecretStoreKey: os.Getenv("AIFORGE_SECRET_KEY"),

		WorkflowWorkerEnabled: envBool("AIFORGE_WORKFLOW_WORKER_ENABLED", true),
		WorkflowSweepInterval: envDuration("AIFORGE_WORKFLOW_SWEEP_INTERVAL", time.Minute),

		SessionMaxContextMessages: envInt("AIFORGE_SESSION_MAX_CONTEXT_MESSAGES", 40),
		SessionMaxContextChars:    envInt("AIFORGE_SESSION_MAX_CONTEXT_CHARS", 60000),
		SessionMinContextMessages: envInt("AIFORGE_SESSION_MIN_CONTEXT_MESSAGES", 2),
		SessionDigestRetention:    envDuration("AIFORGE_SESSION_DIGEST_RETENTION", 7*24*time.Hour),
		SessionIdleRetention:      envDuration("AIFORGE_SESSION_IDLE_RETENTION", 90*24*time.Hour),
		SessionPurgeAfter:         envDuration("AIFORGE_SESSION_PURGE_AFTER", 30*24*time.Hour),
		SessionRetentionInterval:  envDuration("AIFORGE_SESSION_RETENTION_INTERVAL", time.Hour),
		SessionRetentionBatch:     envInt("AIFORGE_SESSION_RETENTION_BATCH", 500),

		DriftInterval:   envDuration("AIFORGE_DRIFT_INTERVAL", time.Hour),
		DriftWindow:     envDuration("AIFORGE_DRIFT_WINDOW", 24*time.Hour),
		DriftMinSamples: envInt("AIFORGE_DRIFT_MIN_SAMPLES", 100),

		PrometheusURL:       os.Getenv("AIFORGE_PROMETHEUS_URL"),
		AlertmanagerURL:     os.Getenv("AIFORGE_ALERTMANAGER_URL"),
		GrafanaURL:          os.Getenv("AIFORGE_GRAFANA_URL"),
		GrafanaDashboardUID: envString("AIFORGE_GRAFANA_DASHBOARD_UID", "aiforge-prediction-ops"),

		FrontendURL:               envString("AIFORGE_FRONTEND_URL", "http://localhost:5173"),
		PasswordResetTokenTTL:     envDuration("AIFORGE_PASSWORD_RESET_TOKEN_TTL", 30*time.Minute),
		EmailVerificationTokenTTL: envDuration("AIFORGE_EMAIL_VERIFICATION_TOKEN_TTL", 24*time.Hour),

		SMTPHost:          os.Getenv("AIFORGE_SMTP_HOST"),
		SMTPPort:          envInt("AIFORGE_SMTP_PORT", 587),
		SMTPUsername:      os.Getenv("AIFORGE_SMTP_USERNAME"),
		SMTPPassword:      os.Getenv("AIFORGE_SMTP_PASSWORD"),
		SMTPFrom:          os.Getenv("AIFORGE_SMTP_FROM"),
		SMTPAllowInsecure: envBool("AIFORGE_SMTP_ALLOW_INSECURE", false),

		SocialLoginEnabled:      envBool("AIFORGE_SOCIAL_LOGIN_ENABLED", false),
		GoogleOAuthClientID:     os.Getenv("AIFORGE_GOOGLE_OAUTH_CLIENT_ID"),
		GoogleOAuthClientSecret: os.Getenv("AIFORGE_GOOGLE_OAUTH_CLIENT_SECRET"),
		GoogleOAuthRedirectURL:  os.Getenv("AIFORGE_GOOGLE_OAUTH_REDIRECT_URL"),
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	switch strings.ToLower(c.LogLevel) {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("invalid AIFORGE_LOG_LEVEL %q", c.LogLevel)
	}
	if c.ShutdownTimeout <= 0 {
		return fmt.Errorf("AIFORGE_SHUTDOWN_TIMEOUT must be positive, got %s", c.ShutdownTimeout)
	}
	if c.OTelSampleRatio < 0 || c.OTelSampleRatio > 1 {
		return fmt.Errorf("AIFORGE_OTEL_SAMPLE_RATIO must be in [0,1], got %v", c.OTelSampleRatio)
	}
	if c.JWTSecret == "" {
		return fmt.Errorf("AIFORGE_JWT_SECRET must not be empty")
	}
	if c.SocialLoginEnabled {
		// Fail fast at boot rather than 500 at runtime (P-016 §Config).
		if c.GoogleOAuthClientID == "" || c.GoogleOAuthClientSecret == "" || c.GoogleOAuthRedirectURL == "" {
			return fmt.Errorf("AIFORGE_SOCIAL_LOGIN_ENABLED=true requires AIFORGE_GOOGLE_OAUTH_CLIENT_ID, _CLIENT_SECRET and _REDIRECT_URL")
		}
	}
	return nil
}

// parseCSV splits a comma-separated env value into trimmed, non-empty items.
func parseCSV(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func envString(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}

func envFloat(key string, def float64) float64 {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
