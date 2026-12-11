package main

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/evaluation"
	"github.com/aiforge/aiforge/internal/modules/model_registry"
	"github.com/aiforge/aiforge/internal/modules/plugin"
	"github.com/aiforge/aiforge/internal/modules/training"
)

// pluginDispatchExecutor is the training-seam adapter (P-122). It implements
// training.Executor and routes a job whose algorithm is "plugin:<name>[@ver]"
// to the isolated plugin runtime via plugin.Service; every other algorithm goes
// to the built-in executor (Python runtime, or the noop stand-in in dev). A
// plugin-trained candidate flows through the UNCHANGED registry → evaluation →
// P-051 acceptance gate — no shortcut.
type pluginDispatchExecutor struct {
	builtin  training.Executor // nil in dev without a Python runtime
	plugins  *plugin.Service
	resolver training.VersionResolver // resolves the feature set version ref
}

func (e *pluginDispatchExecutor) Execute(ctx context.Context, job *training.Job) (*training.Result, error) {
	if !plugin.IsPluginAlgorithm(job.Algorithm) {
		if e.builtin != nil {
			return e.builtin.Execute(ctx, job)
		}
		// Match training.noopExecutor so the dev/test control plane (no Python
		// runtime, no plugin) still exercises orchestration end to end.
		return &training.Result{Metrics: map[string]any{"placeholder": 1.0}}, nil
	}
	ref, err := e.resolver.ResolveFeatureSetVersion(ctx, job.FeatureSetVersionID)
	if err != nil {
		return nil, err
	}
	if ref.StorageKey == "" {
		return nil, fmt.Errorf("feature set version has no materialized storage key")
	}
	artifactKey := fmt.Sprintf("models/%s/%s/artifact.bin", job.WorkspaceID, job.ID)
	res, err := e.plugins.RunAlgorithmTrain(ctx, job.WorkspaceID, job.Algorithm, plugin.TrainRequest{
		ProblemType:  ref.ProblemType,
		TargetColumn: ref.TargetColumn,
		SourceKey:    ref.StorageKey,
		ArtifactKey:  artifactKey,
		Hyperparams:  job.Hyperparams,
		Transforms:   ref.Transforms,
	})
	if err != nil {
		return nil, err
	}
	return &training.Result{Metrics: res.Metrics, ArtifactKey: res.ArtifactKey}, nil
}

// pluginMetricEvaluator is the evaluation-seam adapter (P-122). It runs the
// built-in evaluator, then appends every usable metric plugin's named numbers
// to the report. Plugin metrics land in report["metrics"] (numeric, so the
// P-051 acceptance gate reads them exactly like built-ins) while their
// provenance is recorded SEPARATELY in report["metric_provenance"] so an
// approver can see which numbers a plugin produced — the gate's numeric shape
// is never polluted.
type pluginMetricEvaluator struct {
	builtin evaluation.Evaluator
	plugins *plugin.Service
}

func (e *pluginMetricEvaluator) Evaluate(ctx context.Context, job *evaluation.Job, model *model_registry.Model, ref evaluation.FeatureSetVersionRef) (map[string]any, error) {
	report, err := e.builtin.Evaluate(ctx, job, model, ref)
	if err != nil {
		return nil, err
	}
	if report == nil {
		report = map[string]any{}
	}
	mr, err := e.plugins.RunMetrics(ctx, model.WorkspaceID, plugin.MetricRequest{
		ProblemType: ref.ProblemType,
		FrameKey:    ref.StorageKey,
	})
	if err != nil {
		// A plugin-metric failure must not fail an otherwise-good evaluation.
		return report, nil
	}
	if len(mr.Metrics) == 0 {
		return report, nil
	}
	metrics, _ := report["metrics"].(map[string]any)
	if metrics == nil {
		metrics = map[string]any{}
	}
	provenance := map[string]any{}
	for name, val := range mr.Metrics {
		if _, exists := metrics[name]; exists {
			// Never let a plugin shadow a built-in metric the gate may rely on.
			continue
		}
		metrics[name] = val
		provenance[name] = mr.Provenance[name]
	}
	report["metrics"] = metrics
	if len(provenance) > 0 {
		report["metric_provenance"] = provenance
	}
	return report, nil
}

// pluginConnectorFetcher is the dataset/connector-seam adapter (P-122): it
// satisfies connector.PluginConnectorFetcher by method shape, translating a
// connector's plugin pull into plugin.Service.RunConnectorFetch. The connector
// module never imports plugin.
type pluginConnectorFetcher struct{ plugins *plugin.Service }

func (f pluginConnectorFetcher) FetchPlugin(ctx context.Context, workspaceID uuid.UUID, name string, version int, params, secrets map[string]string) (string, error) {
	cfg := make(map[string]any, len(params))
	for k, v := range params {
		cfg[k] = v
	}
	res, err := f.plugins.RunConnectorFetch(ctx, workspaceID, name, version, cfg, secrets)
	if err != nil {
		return "", err
	}
	return res.OutputKey, nil
}
