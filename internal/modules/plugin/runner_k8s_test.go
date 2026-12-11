package plugin

import (
	"context"
	"strings"
	"testing"
)

func testRunner() *KubernetesRunner {
	return NewKubernetesRunner(KubernetesConfig{}, nil)
}

// TestBuildPlanIsolationInvariants asserts every isolation control the plugin-
// runner chart promises is set on the pod plan the runner produces.
func TestBuildPlanIsolationInvariants(t *testing.T) {
	r := testRunner()
	plan := r.BuildPlan(Invocation{
		Op:     OpTrain,
		Type:   TypeAlgorithm,
		Image:  "registry.example.com/xgb@sha256:" + hex64,
		Digest: "sha256:" + hex64,
		Manifest: Manifest{
			Entrypoint: []string{"/run"},
			Resources:  Resources{CPU: "500m", Memory: "512Mi", WallTimeSecMax: 120},
		},
		InputPrefix:  "plugin-io/ws/in/",
		OutputPrefix: "plugin-io/ws/out/",
		ScopedToken:  "scoped-abc",
		Config:       map[string]string{"api_key": "s3cr3t"},
	})

	if plan.AutomountToken {
		t.Error("plugin pod must NOT mount a Kubernetes API token")
	}
	if !plan.RunAsNonRoot || !plan.ReadOnlyRootFS || !plan.DropAllCapabilities {
		t.Error("plugin pod must run non-root, read-only rootfs, all caps dropped")
	}
	if plan.ActiveDeadlineSeconds != 120 {
		t.Errorf("wall-time = %d, want 120 (from manifest)", plan.ActiveDeadlineSeconds)
	}
	if plan.CPULimit != "500m" || plan.MemoryLimit != "512Mi" {
		t.Errorf("resource limits not carried from manifest: %+v", plan)
	}
	if !strings.HasPrefix(plan.Image, "registry.example.com/xgb@sha256:") {
		t.Errorf("image must be digest-pinned, got %q", plan.Image)
	}
	// No ambient credentials: env must carry the scoped token + namespaced config
	// only, and nothing that looks like a platform DB/storage secret.
	if plan.Env["AIFORGE_PLUGIN_SCOPED_TOKEN"] != "scoped-abc" {
		t.Error("scoped token missing from env")
	}
	if plan.Env["AIFORGE_PLUGIN_CONFIG_api_key"] != "s3cr3t" {
		t.Error("config key must be namespaced into env")
	}
	for k := range plan.Env {
		if strings.Contains(k, "DSN") || k == "AIFORGE_STORAGE_SECRET_KEY" || strings.Contains(k, "JWT") {
			t.Errorf("env leaks a platform credential var: %q", k)
		}
	}
}

func TestBuildPlanWallTimeClamped(t *testing.T) {
	r := NewKubernetesRunner(KubernetesConfig{MaxWallTimeSec: 300}, nil)
	// Manifest asks for more than the ceiling → clamped.
	plan := r.BuildPlan(Invocation{Op: OpTrain, Type: TypeAlgorithm,
		Manifest: Manifest{Entrypoint: []string{"/run"}, Resources: Resources{WallTimeSecMax: 9999}}})
	if plan.ActiveDeadlineSeconds != 300 {
		t.Errorf("wall-time not clamped to ceiling: %d", plan.ActiveDeadlineSeconds)
	}
	// Manifest omits it → default.
	plan = r.BuildPlan(Invocation{Op: OpTrain, Type: TypeAlgorithm,
		Manifest: Manifest{Entrypoint: []string{"/run"}}})
	if plan.ActiveDeadlineSeconds != 300 { // default clamped to max too
		t.Errorf("default wall-time wrong: %d", plan.ActiveDeadlineSeconds)
	}
}

func TestBuildPlanEgressOnlyForConnector(t *testing.T) {
	r := testRunner()
	// A non-connector manifest that (illegally) carries egress must still get NO
	// network on the pod plan — defence in depth over validateManifest.
	algo := r.BuildPlan(Invocation{Op: OpTrain, Type: TypeAlgorithm,
		Manifest: Manifest{Entrypoint: []string{"/run"}, Egress: []string{"evil.example.com:443"}}})
	if len(algo.Egress) != 0 {
		t.Errorf("non-connector plugin must have no egress, got %v", algo.Egress)
	}
	conn := r.BuildPlan(Invocation{Op: OpFetch, Type: TypeConnector,
		Manifest: Manifest{Entrypoint: []string{"/run"}, Egress: []string{"db.example.com:5432"}}})
	if len(conn.Egress) != 1 || conn.Egress[0] != "db.example.com:5432" {
		t.Errorf("connector egress allowlist not carried: %v", conn.Egress)
	}
}

func TestKubernetesRunnerUnconfiguredLauncher(t *testing.T) {
	r := testRunner() // nil launcher
	if _, err := r.Invoke(context.Background(), Invocation{Op: OpSmoke, Type: TypeAlgorithm,
		Manifest: Manifest{Entrypoint: []string{"/run"}}}); err == nil {
		t.Fatal("a runner with no launcher must refuse to invoke")
	}
}
