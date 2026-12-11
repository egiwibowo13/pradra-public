package plugin

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// AlgorithmPrefix marks a training algorithm as a plugin reference. A job whose
// algorithm is "plugin:<name>" or "plugin:<name>@<version>" dispatches to the
// isolated plugin runtime instead of the built-in Python training runtime; any
// other algorithm string is a built-in and never touches this module.
const AlgorithmPrefix = "plugin:"

// IsPluginAlgorithm reports whether algo names a plugin algorithm.
func IsPluginAlgorithm(algo string) bool {
	return strings.HasPrefix(strings.TrimSpace(algo), AlgorithmPrefix)
}

// ParseRef splits "plugin:name" or "plugin:name@3" into (name, version). A
// version of 0 means "highest enabled".
func ParseRef(ref string) (name string, version int, err error) {
	ref = strings.TrimSpace(ref)
	ref = strings.TrimPrefix(ref, AlgorithmPrefix)
	if ref == "" {
		return "", 0, domerr.New(domerr.CodeInvalidInput, "plugin reference is empty")
	}
	if at := strings.LastIndex(ref, "@"); at >= 0 {
		name = ref[:at]
		v, perr := strconv.Atoi(ref[at+1:])
		if perr != nil || v < 1 {
			return "", 0, domerr.New(domerr.CodeInvalidInput, "plugin version must be a positive integer")
		}
		version = v
	} else {
		name = ref
	}
	if name == "" {
		return "", 0, domerr.New(domerr.CodeInvalidInput, "plugin name is empty")
	}
	return name, version, nil
}

// pinnedImageRef returns the digest-pinned image to run: repo@sha256:… derived
// from the version's image_ref and digest. If image_ref already carries a
// digest, its repo part is reused; a bare repo:tag is rewritten to repo@digest
// so a pod NEVER runs a mutable tag even if image_ref happened to carry one.
func pinnedImageRef(v *Version) string {
	repo := v.ImageRef
	if i := strings.Index(repo, "@"); i >= 0 {
		repo = repo[:i]
	} else if i := strings.LastIndex(repo, ":"); i >= 0 && !strings.Contains(repo[i:], "/") {
		repo = repo[:i]
	}
	if repo == "" {
		return v.ImageDigest
	}
	return repo + "@" + v.ImageDigest
}

// provenance renders a plugin@version label recorded in reports and lineage
// (metric provenance, feature-set transform lineage) so an approver can see
// exactly what code produced a number.
func provenance(p *Plugin, v *Version) string {
	return fmt.Sprintf("plugin:%s@%d", p.Name, v.Version)
}

// invoke stages I/O (when a Stager is wired) and runs one plugin invocation.
// The staging fields default to empty when no Stager is configured — the stub
// and test runners tolerate that; the production runner requires real staging.
func (s *Service) invoke(ctx context.Context, workspaceID uuid.UUID, p *Plugin, v *Version, op Op, payload map[string]any, config map[string]string) (Result, error) {
	in := Invocation{
		Op: op, Type: p.Type, Image: pinnedImageRef(v), Digest: v.ImageDigest, Manifest: v.Manifest,
		Payload: payload, Config: config,
	}
	if s.stager != nil {
		st, err := s.stager.Stage(ctx, workspaceID, op)
		if err != nil {
			return Result{}, domerr.Wrap(domerr.CodeInternal, "stage plugin input", err)
		}
		in.InputPrefix, in.OutputPrefix, in.ScopedToken = st.InputPrefix, st.OutputPrefix, st.Token
	}
	return s.runner.Invoke(ctx, in)
}

// ── algorithm (training seam) ────────────────────────────────────────────────

// TrainRequest is the non-secret body handed to an algorithm plugin. It mirrors
// the built-in training runtime's /train contract (docs/future/03): the plugin
// reads SourceKey, writes ArtifactKey, and returns metrics.
type TrainRequest struct {
	ProblemType  string
	TargetColumn string
	SourceKey    string
	ArtifactKey  string
	Hyperparams  map[string]any
	Transforms   map[string]any
}

// TrainResult is what an algorithm plugin produced.
type TrainResult struct {
	Metrics     map[string]any
	ArtifactKey string
	Provenance  string // plugin:<name>@<version> — the lineage anchor
}

// RunAlgorithmTrain resolves the plugin named by algoRef (usable from
// workspaceID), invokes it for training in the isolated runtime, and returns
// its metrics + artifact. The candidate it produces then flows through the
// UNCHANGED model_registry → evaluation → P-051 acceptance gate — a plugin
// algorithm earns no shortcut around the gate.
func (s *Service) RunAlgorithmTrain(ctx context.Context, workspaceID uuid.UUID, algoRef string, req TrainRequest) (TrainResult, error) {
	name, version, err := ParseRef(algoRef)
	if err != nil {
		return TrainResult{}, err
	}
	p, v, err := s.repo.ResolveUsableVersion(ctx, workspaceID, TypeAlgorithm, name, version)
	if err != nil {
		return TrainResult{}, err
	}
	payload := map[string]any{
		"problem_type":  req.ProblemType,
		"target_column": req.TargetColumn,
		"source_key":    req.SourceKey,
		"artifact_key":  req.ArtifactKey,
		"hyperparams":   req.Hyperparams,
		"transforms":    req.Transforms,
	}
	res, err := s.invoke(ctx, workspaceID, p, v, OpTrain, payload, nil)
	if err != nil {
		return TrainResult{}, err
	}
	out := TrainResult{Provenance: provenance(p, v), ArtifactKey: req.ArtifactKey}
	if m, ok := res.Output["metrics"].(map[string]any); ok {
		out.Metrics = m
	}
	if ak, ok := res.Output["artifact_key"].(string); ok && ak != "" {
		out.ArtifactKey = ak
	}
	return out, nil
}

// ── metric (evaluation seam) ─────────────────────────────────────────────────

// MetricRequest is the non-secret body for metric plugins: a reference to the
// staged evaluation frame (predictions + labels) plus the problem type.
type MetricRequest struct {
	ProblemType string
	FrameKey    string
	Payload     map[string]any
}

// MetricResult is the union of every usable metric plugin's named numbers, plus
// the provenance of each metric so the report can label built-in vs plugin.
type MetricResult struct {
	Metrics    map[string]float64
	Provenance map[string]string // metric name → plugin:<name>@<version>
}

// RunMetrics fans the evaluation frame out to every metric plugin usable from
// workspaceID and merges their named numeric metrics. A single plugin failing
// is logged and skipped — a broken plugin metric must not fail the whole
// evaluation (mirrors the P-142 judge-outage rule). On a name collision the
// first plugin wins and the collision is logged (a plugin cannot silently
// shadow a built-in or another plugin's metric).
func (s *Service) RunMetrics(ctx context.Context, workspaceID uuid.UUID, req MetricRequest) (MetricResult, error) {
	usable, err := s.repo.ListUsableByType(ctx, workspaceID, TypeMetric)
	if err != nil {
		return MetricResult{}, err
	}
	out := MetricResult{Metrics: map[string]float64{}, Provenance: map[string]string{}}
	payload := map[string]any{"problem_type": req.ProblemType, "frame_key": req.FrameKey}
	for k, v := range req.Payload {
		payload[k] = v
	}
	for _, up := range usable {
		prov := provenance(up.Plugin, up.Version)
		res, err := s.invoke(ctx, workspaceID, up.Plugin, up.Version, OpMetric, payload, nil)
		if err != nil {
			s.log.Warn("plugin: metric invocation failed (skipped)", "plugin", prov, "err", err)
			continue
		}
		metrics, ok := res.Output["metrics"].(map[string]any)
		if !ok {
			s.log.Warn("plugin: metric returned no metrics map (skipped)", "plugin", prov)
			continue
		}
		for name, raw := range metrics {
			f, ok := toFloat(raw)
			if !ok {
				continue
			}
			if _, exists := out.Metrics[name]; exists {
				s.log.Warn("plugin: metric name collision, keeping first", "metric", name, "plugin", prov)
				continue
			}
			out.Metrics[name] = f
			out.Provenance[name] = prov
		}
	}
	return out, nil
}

// ── connector (dataset seam) ─────────────────────────────────────────────────

// ConnectorFetchResult references the object-storage key the connector plugin
// wrote its extracted CSV/JSONL to, plus provenance.
type ConnectorFetchResult struct {
	OutputKey  string
	Provenance string
}

// RunConnectorFetch resolves a connector plugin usable from workspaceID and
// invokes its extract op. cfg is the non-secret source config; secrets arrive
// via config resolved from the platform secret facility by the caller.
func (s *Service) RunConnectorFetch(ctx context.Context, workspaceID uuid.UUID, name string, version int, cfg map[string]any, secrets map[string]string) (ConnectorFetchResult, error) {
	p, v, err := s.repo.ResolveUsableVersion(ctx, workspaceID, TypeConnector, name, version)
	if err != nil {
		return ConnectorFetchResult{}, err
	}
	res, err := s.invoke(ctx, workspaceID, p, v, OpFetch, map[string]any{"config": cfg}, secrets)
	if err != nil {
		return ConnectorFetchResult{}, err
	}
	out := ConnectorFetchResult{Provenance: provenance(p, v)}
	if k, ok := res.Output["output_key"].(string); ok {
		out.OutputKey = k
	}
	return out, nil
}

// ── transform (feature engineering seam) ─────────────────────────────────────

// TransformRef pins a transform plugin version exactly (by version id) so
// serving replays the same code the feature set was materialized with — the
// train/serve consistency requirement (docs/09) applied to plugins.
type TransformRef struct {
	VersionID uuid.UUID
	Name      string
	Version   int
}

// TransformResult references the transformed column frame the plugin produced.
type TransformResult struct {
	OutputKey  string
	Provenance string
}

// ResolveTransform resolves a transform plugin usable from workspaceID, for
// recording its pinned lineage on a feature set version at materialize time.
func (s *Service) ResolveTransform(ctx context.Context, workspaceID uuid.UUID, name string, version int) (TransformRef, error) {
	p, v, err := s.repo.ResolveUsableVersion(ctx, workspaceID, TypeTransform, name, version)
	if err != nil {
		return TransformRef{}, err
	}
	return TransformRef{VersionID: v.ID, Name: p.Name, Version: v.Version}, nil
}

// RunTransformPinned replays the EXACT pinned version (by id) recorded in a
// feature set's lineage. Used at both materialize and serve time so the two
// never disagree. A version that has since been disabled or lost its grant no
// longer resolves — the pin is only replayable while the plugin remains usable.
func (s *Service) RunTransformPinned(ctx context.Context, workspaceID, versionID uuid.UUID, frameKey string, payload map[string]any) (TransformResult, error) {
	p, v, err := s.repo.GetUsableVersionByID(ctx, workspaceID, versionID)
	if err != nil {
		return TransformResult{}, err
	}
	body := map[string]any{"frame_key": frameKey}
	for k, val := range payload {
		body[k] = val
	}
	res, err := s.invoke(ctx, workspaceID, p, v, OpTransform, body, nil)
	if err != nil {
		return TransformResult{}, err
	}
	out := TransformResult{Provenance: provenance(p, v)}
	if k, ok := res.Output["output_key"].(string); ok {
		out.OutputKey = k
	}
	return out, nil
}

// toFloat coerces JSON-decoded numbers (float64) and ints to float64.
func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
