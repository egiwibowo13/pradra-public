package plugin

import (
	"context"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// KubernetesConfig configures the isolated plugin runtime (P-122). It mirrors
// the plugin-runner Helm chart (deploy/helm/plugin-runner): the same namespace,
// service account, and caps the standing guardrails were laid down with.
type KubernetesConfig struct {
	Namespace          string // dedicated, default-deny namespace
	ServiceAccount     string // no-token SA plugin pods run as
	RunAsUser          int64  // non-root uid
	DefaultWallTimeSec int    // used when a manifest omits wall_time_sec_max
	MaxWallTimeSec     int    // hard ceiling on any invocation
}

func (c KubernetesConfig) withDefaults() KubernetesConfig {
	if c.Namespace == "" {
		c.Namespace = "aiforge-plugins"
	}
	if c.ServiceAccount == "" {
		c.ServiceAccount = "aiforge-plugin"
	}
	if c.RunAsUser == 0 {
		c.RunAsUser = 65532
	}
	if c.DefaultWallTimeSec <= 0 {
		c.DefaultWallTimeSec = 600
	}
	if c.MaxWallTimeSec <= 0 {
		c.MaxWallTimeSec = 3600
	}
	return c
}

// PodPlan is the client-agnostic, security-relevant description of ONE
// invocation pod. The JobLauncher turns it into a batch/v1 Job — this struct is
// what the plugin module can build and TEST without importing client-go. Every
// field here is an isolation control; see runner_k8s_test.go for the invariants
// asserted on it.
type PodPlan struct {
	Name           string
	Namespace      string
	ServiceAccount string
	// AutomountToken is always false — plugin code never gets a Kubernetes API
	// token. Kept as a field (not a constant) so a test can assert it.
	AutomountToken bool
	Image          string // digest-pinned repo@sha256:…
	Args           []string
	// Env carries ONLY the scoped staging refs + the manifest's declared config
	// keys. It never contains a platform DB DSN or long-lived storage secret —
	// there is no field on Invocation to source those from.
	Env map[string]string

	CPULimit    string // from manifest; cluster LimitRange enforces the max
	MemoryLimit string

	ActiveDeadlineSeconds int // wall-time kill

	RunAsNonRoot        bool
	ReadOnlyRootFS      bool
	DropAllCapabilities bool

	// Egress is the connector plugin's declared allowlist; the launcher stamps a
	// narrow allow NetworkPolicy for it. Empty for every non-connector plugin,
	// which therefore has no network at all (default-deny only).
	Egress []string
}

// JobLauncher stamps an invocation Job (and, when the plan declares egress, its
// allow NetworkPolicy) into the cluster, waits for completion within the
// deadline, and returns the plugin's Result read back from the output prefix.
// The client-go/kubectl implementation is deferred (no cluster provisioned —
// see deploy/README.md); a nil launcher makes the runner report "not
// configured", the same posture as LocalStubRunner.
type JobLauncher interface {
	Launch(ctx context.Context, plan PodPlan) (Result, error)
}

// KubernetesRunner is the production Runner: it translates an Invocation into an
// isolated PodPlan and hands it to a JobLauncher. It holds NO cluster
// credentials itself — those live in the launcher.
type KubernetesRunner struct {
	cfg      KubernetesConfig
	launcher JobLauncher
}

// NewKubernetesRunner builds a KubernetesRunner. launcher may be nil until the
// cluster-facing implementation is wired.
func NewKubernetesRunner(cfg KubernetesConfig, launcher JobLauncher) *KubernetesRunner {
	return &KubernetesRunner{cfg: cfg.withDefaults(), launcher: launcher}
}

// Invoke builds the isolated pod plan and launches it.
func (r *KubernetesRunner) Invoke(ctx context.Context, in Invocation) (Result, error) {
	plan := r.BuildPlan(in)
	if r.launcher == nil {
		return Result{}, domerr.New(domerr.CodeInternal,
			"plugin JobLauncher is not configured; isolated plugin runtime unavailable")
	}
	return r.launcher.Launch(ctx, plan)
}

// BuildPlan renders the isolated PodPlan for an invocation. Exported so it can
// be unit-tested (the isolation guarantees live here, not in the launcher).
func (r *KubernetesRunner) BuildPlan(in Invocation) PodPlan {
	deadline := in.Manifest.Resources.WallTimeSecMax
	if deadline <= 0 {
		deadline = r.cfg.DefaultWallTimeSec
	}
	if deadline > r.cfg.MaxWallTimeSec {
		deadline = r.cfg.MaxWallTimeSec
	}

	// Env: scoped staging + declared config keys ONLY. Note there is nothing to
	// copy platform credentials from — Invocation carries none.
	env := map[string]string{}
	if in.InputPrefix != "" {
		env["AIFORGE_PLUGIN_INPUT_PREFIX"] = in.InputPrefix
	}
	if in.OutputPrefix != "" {
		env["AIFORGE_PLUGIN_OUTPUT_PREFIX"] = in.OutputPrefix
	}
	if in.ScopedToken != "" {
		env["AIFORGE_PLUGIN_SCOPED_TOKEN"] = in.ScopedToken
	}
	env["AIFORGE_PLUGIN_OP"] = string(in.Op)
	for k, v := range in.Config {
		// Config keys are namespaced so they can never collide with or overwrite
		// the reserved AIFORGE_PLUGIN_* staging vars above.
		env["AIFORGE_PLUGIN_CONFIG_"+k] = v
	}

	args := append([]string{}, in.Manifest.Entrypoint...)
	args = append(args, string(in.Op))

	// Egress is honoured only for connector plugins; anything else runs with the
	// default-deny policy and no network, regardless of what a manifest declares
	// (validateManifest already refuses egress on non-connectors, but enforce it
	// here too so a stale row can't reopen the network).
	var egress []string
	if in.Type == TypeConnector {
		egress = append(egress, in.Manifest.Egress...)
	}

	return PodPlan{
		Name:                  "plugin-inv-" + shortID(),
		Namespace:             r.cfg.Namespace,
		ServiceAccount:        r.cfg.ServiceAccount,
		AutomountToken:        false,
		Image:                 in.Image,
		Args:                  args,
		Env:                   env,
		CPULimit:              in.Manifest.Resources.CPU,
		MemoryLimit:           in.Manifest.Resources.Memory,
		ActiveDeadlineSeconds: deadline,
		RunAsNonRoot:          true,
		ReadOnlyRootFS:        true,
		DropAllCapabilities:   true,
		Egress:                egress,
	}
}

// shortID is a small unique suffix for a Job name (the launcher still guards
// against collisions on create).
func shortID() string { return uuid.NewString()[:8] }
