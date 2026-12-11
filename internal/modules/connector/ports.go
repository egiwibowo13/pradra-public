package connector

import (
	"context"
	"io"

	"github.com/google/uuid"
)

// The connector module orchestrates the dataset module and encrypts secrets,
// but depends on neither directly. Each collaborator is the narrowest interface
// the module needs, implemented by an adapter in cmd/aiforge — the same pattern
// training, deployment, monitoring, and retraining already use.

// DatasetSink is the write path into the dataset module. A sync pulls a CSV and
// hands it here; the sink stages, validates, and freezes it into an immutable
// dataset version, applying the same validation gate an interactive upload
// takes. Implemented over dataset.Service.
type DatasetSink interface {
	Ingest(ctx context.Context, in DatasetIngest, r io.Reader) (DatasetVersionRef, error)
}

// DatasetIngest is a request to turn a pulled CSV into a dataset version. A nil
// DatasetID creates a new family; otherwise a version is appended to it.
type DatasetIngest struct {
	WorkspaceID uuid.UUID
	DatasetID   *uuid.UUID
	Name        string
	Description string
	CreatedBy   *uuid.UUID
}

// DatasetVersionRef is the coordinates of the version a sync produced.
type DatasetVersionRef struct {
	DatasetID     uuid.UUID
	VersionID     uuid.UUID
	VersionNumber int
	RowCount      int64
}

// Cipher seals and opens a connector's secret at rest. secret.Box satisfies it.
// When nil, the service refuses to store secrets rather than persisting them in
// the clear.
type Cipher interface {
	Seal(plaintext []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}

// Adapter pulls rows from one source type and streams them as CSV (header +
// rows). The returned reader is the connector's entire contribution to a
// dataset version; the caller closes it. workspaceID scopes the pull (a plugin
// adapter needs it to resolve a plugin usable from that workspace; the built-in
// SQL/S3 adapters ignore it). cfg is the non-secret config, cred the decrypted
// credential (may be zero when the source needs none).
type Adapter interface {
	Fetch(ctx context.Context, workspaceID uuid.UUID, cfg SourceConfig, cred Credential) (io.ReadCloser, error)
}

// WorkspaceOrgLookup resolves the organization a workspace belongs to.
// Connectors are workspace-scoped but the central secret store (P-148) is
// org-scoped, so a secret_id reference check needs to cross that boundary.
// Implemented over workspace.Service in cmd/aiforge.
type WorkspaceOrgLookup interface {
	OrgOf(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error)
}

// SecretStore is the central secret store (P-148), consumed here as a
// narrow, primitive-only interface so this module never imports secretstore
// — *secretstore.Service satisfies this structurally, the same decoupling
// Cipher already gives us in the other direction.
type SecretStore interface {
	// Lookup returns a secret's org and type without decrypting it, for a
	// save-time reference check.
	Lookup(ctx context.Context, id uuid.UUID) (orgID uuid.UUID, secretType string, err error)
	// Resolve decrypts a secret's payload for use at sync time.
	Resolve(ctx context.Context, id uuid.UUID, expectedType string) (map[string]string, error)
}

// Secret store types a connector's secret_id may carry, keyed by whether the
// connector is a SQL source or S3. Declared locally (not imported) to keep
// the decoupling total.
const (
	secretTypeDBCredential = "db_credential"
	secretTypeS3Credential = "s3_credential"
)

func expectedSecretType(t Type) string {
	if t.IsSQL() {
		return secretTypeDBCredential
	}
	return secretTypeS3Credential
}
