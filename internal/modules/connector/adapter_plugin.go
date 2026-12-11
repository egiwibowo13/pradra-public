package connector

import (
	"context"
	"io"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// PluginConnectorFetcher runs a connector plugin's extract op in the isolated
// plugin runtime (P-122) and returns the object-storage key it wrote its
// CSV/JSONL to. Satisfied by an adapter over *plugin.Service in cmd/aiforge —
// the connector module never imports plugin, the same structural-typing
// decoupling used for DatasetSink/SecretStore.
type PluginConnectorFetcher interface {
	FetchPlugin(ctx context.Context, workspaceID uuid.UUID, name string, version int, params, secrets map[string]string) (outputKey string, err error)
}

// ObjectReader reads a produced object back from storage. *storage.Client
// satisfies it (Get).
type ObjectReader interface {
	Get(ctx context.Context, key string) (io.ReadCloser, error)
}

// PluginAdapter is the connector Adapter for TypePlugin: it dispatches the pull
// to a connector plugin, then streams the object the plugin produced back into
// the dataset sink. It performs no source I/O itself — the plugin does, in its
// isolated pod — so the platform never runs the plugin's protocol code in-
// process.
type PluginAdapter struct {
	fetcher PluginConnectorFetcher
	objects ObjectReader
}

// NewPluginAdapter builds a plugin connector adapter.
func NewPluginAdapter(f PluginConnectorFetcher, o ObjectReader) *PluginAdapter {
	return &PluginAdapter{fetcher: f, objects: o}
}

// Fetch resolves and invokes the connector plugin named in cfg, then opens the
// object it wrote. The connector's decrypted Credential is forwarded as the
// plugin's secret config (never logged); cfg.PluginParams is the non-secret
// config.
func (a *PluginAdapter) Fetch(ctx context.Context, workspaceID uuid.UUID, cfg SourceConfig, cred Credential) (io.ReadCloser, error) {
	if a.fetcher == nil || a.objects == nil {
		return nil, domerr.New(domerr.CodeInternal, "plugin connector runtime is not configured")
	}
	if cfg.PluginName == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "config.plugin_name is required")
	}
	key, err := a.fetcher.FetchPlugin(ctx, workspaceID, cfg.PluginName, cfg.PluginVersion, cfg.PluginParams, cred.asConfig())
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, domerr.New(domerr.CodeInternal, "connector plugin produced no output")
	}
	return a.objects.Get(ctx, key)
}

// asConfig maps the non-empty Credential fields into the string config a plugin
// receives (the plugin decides which keys it needs).
func (c Credential) asConfig() map[string]string {
	out := map[string]string{}
	if c.Username != "" {
		out["username"] = c.Username
	}
	if c.Password != "" {
		out["password"] = c.Password
	}
	if c.AccessKey != "" {
		out["access_key"] = c.AccessKey
	}
	if c.SecretKey != "" {
		out["secret_key"] = c.SecretKey
	}
	return out
}
