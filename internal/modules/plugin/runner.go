package plugin

import (
	"context"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Op is the operation a plugin invocation performs. It maps to the interface the
// plugin implements for its type.
type Op string

const (
	OpSmoke     Op = "smoke"     // validation: does the image start & conform?
	OpTrain     Op = "train"     // algorithm: train a model → artifact + metrics
	OpMetric    Op = "metric"    // metric: score an eval frame → named numbers
	OpFetch     Op = "fetch"     // connector: extract a source → CSV/JSONL
	OpTransform Op = "transform" // transform: batch transform a column frame
)

// Invocation is one request into the isolated plugin runtime. It is deliberately
// the ONLY channel: the batch/request-response-through-object-storage-and-REST
// seam described in docs/future/03. Note what this struct does NOT carry — no
// platform DB DSN, no long-lived storage credentials, no ambient secrets. The
// plugin pod reads its input from InputPrefix and writes its output to
// OutputPrefix using ScopedToken (short-lived, scoped to exactly those prefixes)
// and nothing else. "No ambient credentials" is therefore structural, not a
// policy the runner has to remember to apply.
type Invocation struct {
	Op       Op
	Type     Type
	Image    string   // full digest-pinned ref (repo@sha256:…) to run
	Digest   string   // sha256:… image identity (the immutable anchor)
	Manifest Manifest // resource envelope + egress allowlist

	// Scoped object-storage staging. Inputs are staged under InputPrefix; the
	// runner reads back from OutputPrefix. Both live under the invoking
	// workspace's prefix; ScopedToken grants access to those and nothing else.
	InputPrefix  string
	OutputPrefix string
	ScopedToken  string

	// Config carries the manifest's required config keys (may include secrets
	// resolved from the platform secret facility). Never logged, never placed in
	// an audit payload.
	Config map[string]string

	// Payload is the structured, non-secret request body (algorithm/problem
	// type, eval frame reference, transform column list, connector source
	// config). Small metadata only — bulk data goes through the staging prefix.
	Payload map[string]any
}

// Result is what the isolated runtime reports back after an invocation.
type Result struct {
	// Output is the structured response (metrics, artifact key, produced CSV
	// key, named metric values). Bulk outputs are referenced by key, not inlined.
	Output map[string]any
}

// Runner executes a plugin invocation in the isolated runtime and reports the
// result. The production implementation launches a dedicated, network-denied,
// resource-capped pod in the Training Plane (P-080 deploy/ chart) — that lives
// behind this interface exactly like deployment.Provisioner fronts the
// inference runtime. The MVP ships LocalStubRunner (control plane only); tests
// inject a programmable runner.
type Runner interface {
	Invoke(ctx context.Context, in Invocation) (Result, error)
}

// LocalStubRunner is the default runner when no isolated plugin runtime is
// provisioned. It answers OpSmoke as healthy (so registration/validation can be
// exercised end-to-end without a cluster) and refuses real invocations with a
// clear "not configured" error — the same posture as training.noopExecutor and
// deployment.LocalProvisioner. It never runs plugin code and holds no
// credentials.
type LocalStubRunner struct{}

// NewLocalStubRunner builds the default stub runner.
func NewLocalStubRunner() *LocalStubRunner { return &LocalStubRunner{} }

// Invoke returns a trivial success for smoke checks; every other op is refused
// because there is no isolated runtime to run it in yet.
func (LocalStubRunner) Invoke(_ context.Context, in Invocation) (Result, error) {
	if in.Op == OpSmoke {
		return Result{Output: map[string]any{"ok": true, "conforms": true}}, nil
	}
	return Result{}, domerr.New(domerr.CodeInternal,
		"isolated plugin runtime is not provisioned; plugin invocation unavailable")
}
