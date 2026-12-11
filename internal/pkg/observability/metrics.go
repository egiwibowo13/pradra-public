// Package observability provides the baseline telemetry primitives for
// AIForge: a Prometheus metrics registry with an HTTP middleware, and an
// OpenTelemetry tracer provider with an OTLP exporter. It is the single place
// that imports Prometheus and OpenTelemetry so modules depend on this package,
// not the SDKs directly.
package observability

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds the Prometheus collectors for HTTP traffic plus the registry
// that exposes them at /metrics.
type Metrics struct {
	registry   *prometheus.Registry
	requests   *prometheus.CounterVec
	duration   *prometheus.HistogramVec
	inflight   *prometheus.GaugeVec
	prediction *PredictionMetrics
	drift      *DriftMetrics
	generative *GenerativeMetrics
	cost       *CostMetrics
	agent      *AgentMetrics
	toolWorker *ToolWorkerMetrics
}

// predictionLatencyBuckets span the P-062 serving budget: fine granularity
// around the p95<300ms target with a tail out to the 10s runtime timeout.
var predictionLatencyBuckets = []float64{
	0.005, 0.01, 0.025, 0.05, 0.1, 0.2, 0.3, 0.5, 1, 2.5, 5, 10,
}

// PredictionMetrics holds the per-deployment inference collectors (P-070):
// request and error counters plus a serving-latency histogram, all labelled by
// deployment_id, capability_id, and status so a query can aggregate request
// rate, error rate, and latency per deployment.
type PredictionMetrics struct {
	requests *prometheus.CounterVec
	errors   *prometheus.CounterVec
	latency  *prometheus.HistogramVec
}

func newPredictionMetrics() *PredictionMetrics {
	labels := []string{"deployment_id", "capability_id", "status"}
	return &PredictionMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "prediction",
			Name:      "requests_total",
			Help:      "Total prediction requests by deployment, capability, and status.",
		}, labels),
		errors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "prediction",
			Name:      "errors_total",
			Help:      "Prediction requests that did not succeed, by deployment, capability, and status.",
		}, labels),
		latency: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "prediction",
			Name:      "latency_seconds",
			Help:      "Prediction serving latency in seconds.",
			Buckets:   predictionLatencyBuckets,
		}, labels),
	}
}

// Observe records one served prediction. status is a low-cardinality outcome
// class (e.g. success, invalid, unavailable, error); any non-success status
// also increments the error counter so error rate is a direct query.
func (p *PredictionMetrics) Observe(deploymentID, capabilityID, status string, latency time.Duration) {
	p.requests.WithLabelValues(deploymentID, capabilityID, status).Inc()
	if status != "success" {
		p.errors.WithLabelValues(deploymentID, capabilityID, status).Inc()
	}
	p.latency.WithLabelValues(deploymentID, capabilityID, status).Observe(latency.Seconds())
}

// Prediction returns the prediction collectors so a module can record inference
// outcomes without importing Prometheus directly.
func (m *Metrics) Prediction() *PredictionMetrics { return m.prediction }

// Drift returns the drift collectors (P-082).
func (m *Metrics) Drift() *DriftMetrics { return m.drift }

// DriftMetrics holds the per-deployment drift gauges (P-082). Drift is
// computed by a periodic job against a stored baseline, not sampled from
// traffic, so these are gauges written once per drift run — the alert rules in
// observability/alert-rules.yml then treat a drift score exactly like latency
// or error rate, and P-072's Alertmanager routing applies unchanged.
type DriftMetrics struct {
	dataset    *prometheus.GaugeVec
	prediction *prometheus.GaugeVec
	feature    *prometheus.GaugeVec
	lastRun    *prometheus.GaugeVec
	runs       *prometheus.CounterVec
}

func newDriftMetrics() *DriftMetrics {
	deploymentLabels := []string{"deployment_id", "capability_id"}
	return &DriftMetrics{
		dataset: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "drift",
			Name:      "dataset_score",
			Help:      "Data drift score (PSI) of the worst input feature, per deployment.",
		}, deploymentLabels),
		prediction: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "drift",
			Name:      "prediction_score",
			Help:      "Model drift score (PSI) of the live prediction distribution against the training target distribution.",
		}, deploymentLabels),
		feature: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "drift",
			Name:      "feature_score",
			Help:      "Data drift score (PSI) per input feature, per deployment.",
		}, []string{"deployment_id", "capability_id", "feature"}),
		lastRun: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "drift",
			Name:      "last_run_timestamp_seconds",
			Help:      "Unix timestamp of the last completed drift run, per deployment.",
		}, deploymentLabels),
		runs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "drift",
			Name:      "runs_total",
			Help:      "Drift runs by deployment and outcome (succeeded, skipped, failed).",
		}, []string{"deployment_id", "status"}),
	}
}

// ObserveRun publishes the headline scores of one drift run.
//
// Only a succeeded run publishes scores. A run that was skipped (too little
// traffic to compare) or failed measured nothing, and publishing a 0 for it
// would assert "no drift" on no evidence — resolving a real alert the moment a
// deployment goes quiet. Its series are deleted instead, so the score reads as
// absent, and drift_last_run_timestamp_seconds plus drift_runs_total{status}
// remain to alert on staleness.
//
// predictionScore is nil for a capability with no target column; that series is
// likewise deleted rather than held at its last value.
func (d *DriftMetrics) ObserveRun(deploymentID, capabilityID, status string, datasetScore float64, predictionScore *float64) {
	d.runs.WithLabelValues(deploymentID, status).Inc()
	d.lastRun.WithLabelValues(deploymentID, capabilityID).Set(float64(time.Now().Unix()))
	if status != "succeeded" {
		d.dataset.DeleteLabelValues(deploymentID, capabilityID)
		d.prediction.DeleteLabelValues(deploymentID, capabilityID)
		return
	}
	d.dataset.WithLabelValues(deploymentID, capabilityID).Set(datasetScore)
	if predictionScore == nil {
		d.prediction.DeleteLabelValues(deploymentID, capabilityID)
		return
	}
	d.prediction.WithLabelValues(deploymentID, capabilityID).Set(*predictionScore)
}

// ObserveFeature publishes one feature's drift score.
func (d *DriftMetrics) ObserveFeature(deploymentID, capabilityID, feature string, psi float64) {
	d.feature.WithLabelValues(deploymentID, capabilityID, feature).Set(psi)
}

// ResetFeatures drops every per-feature series of a deployment. Called before
// republishing a run's features so a feature that left the contract stops
// reporting its last score forever.
func (d *DriftMetrics) ResetFeatures(deploymentID string) {
	d.feature.DeletePartialMatch(prometheus.Labels{"deployment_id": deploymentID})
}

// Generative returns the generative-serving collectors (P-142).
func (m *Metrics) Generative() *GenerativeMetrics { return m.generative }

// GenerativeMetrics holds the content-filter hit counter (P-142). A filter hit
// is both logged and metered so safety is a queryable metric, not just an audit
// line — a gate rule can then cap the eval-time safety_flag_rate near zero and
// operators can alert on serving-path hits.
type GenerativeMetrics struct {
	filterHits *prometheus.CounterVec
}

func newGenerativeMetrics() *GenerativeMetrics {
	return &GenerativeMetrics{
		filterHits: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "generative",
			Name:      "filter_hits_total",
			Help:      "Content-filter hits on the generative serving path, by capability and stage (input, output).",
		}, []string{"capability_id", "stage"}),
	}
}

// FilterHit counts one content-filter hit.
func (g *GenerativeMetrics) FilterHit(capabilityID, stage string) {
	g.filterHits.WithLabelValues(capabilityID, stage).Inc()
}

// Cost returns the generative token/cost collectors (P-145).
func (m *Metrics) Cost() *CostMetrics { return m.cost }

// CostMetrics holds the generative spend counters + budget gauges (P-145). Token
// and cost counters sit next to the P-070 prediction metrics so a dashboard shows
// cost per capability alongside latency/error/throughput; the budget gauge
// exposes spend-vs-limit so an alert can fire before a hard stop.
type CostMetrics struct {
	tokens      *prometheus.CounterVec
	cost        *prometheus.CounterVec
	budgetSpent *prometheus.GaugeVec
	budgetLimit *prometheus.GaugeVec
}

func newCostMetrics() *CostMetrics {
	return &CostMetrics{
		tokens: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "generative",
			Name:      "tokens_total",
			Help:      "Generative tokens consumed, by capability and direction (input, output).",
		}, []string{"capability_id", "direction"}),
		cost: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "generative",
			Name:      "cost_usd_total",
			Help:      "Generative inference cost in USD, by capability.",
		}, []string{"capability_id"}),
		budgetSpent: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "generative",
			Name:      "budget_spent_usd",
			Help:      "Current-period spend in USD, by budget scope and target.",
		}, []string{"scope", "scope_id"}),
		budgetLimit: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "generative",
			Name:      "budget_limit_usd",
			Help:      "Configured USD budget limit, by budget scope and target.",
		}, []string{"scope", "scope_id"}),
	}
}

// RecordSpend books one prediction's tokens + cost.
func (c *CostMetrics) RecordSpend(capabilityID string, inputTokens, outputTokens int, costUSD float64) {
	c.tokens.WithLabelValues(capabilityID, "input").Add(float64(inputTokens))
	c.tokens.WithLabelValues(capabilityID, "output").Add(float64(outputTokens))
	c.cost.WithLabelValues(capabilityID).Add(costUSD)
}

// SetBudget publishes the current spend-vs-limit for a budget scope. A nil limit
// (token-only budget) leaves the limit gauge unset for that scope.
func (c *CostMetrics) SetBudget(scope, scopeID string, spentUSD float64, limitUSD *float64) {
	c.budgetSpent.WithLabelValues(scope, scopeID).Set(spentUSD)
	if limitUSD != nil {
		c.budgetLimit.WithLabelValues(scope, scopeID).Set(*limitUSD)
	}
}

// Agent returns the agent-run collectors (P-162).
func (m *Metrics) Agent() *AgentMetrics { return m.agent }

// ToolWorker returns the external tool worker collectors (P-201).
func (m *Metrics) ToolWorker() *ToolWorkerMetrics { return m.toolWorker }

// ToolWorkerMetrics holds the external tool queue signals (P-201). They answer
// the two questions an operator actually has when an agent stalls: is anyone
// connected to run these tools, and is the queue draining.
type ToolWorkerMetrics struct {
	jobs      *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	depth     *prometheus.GaugeVec
	connected *prometheus.GaugeVec
}

func newToolWorkerMetrics() *ToolWorkerMetrics {
	return &ToolWorkerMetrics{
		jobs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "tool_worker",
			Name:      "jobs_total",
			Help:      "External tool jobs by pool and terminal status.",
		}, []string{"pool", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "tool_worker",
			Name:      "job_duration_seconds",
			Help:      "Wall time from enqueue to result, including time waiting for a worker to claim.",
			Buckets:   []float64{0.1, 0.25, 0.5, 1, 2, 5, 10, 30, 60},
		}, []string{"pool"}),
		depth: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "tool_worker",
			Name:      "queue_depth",
			Help:      "Pending external tool jobs per pool.",
		}, []string{"pool"}),
		connected: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "tool_worker",
			Name:      "workers_connected",
			Help:      "Worker instances currently registered per pool.",
		}, []string{"pool"}),
	}
}

// JobFinished records one terminal job.
func (t *ToolWorkerMetrics) JobFinished(pool, status string, seconds float64) {
	t.jobs.WithLabelValues(pool, status).Inc()
	t.duration.WithLabelValues(pool).Observe(seconds)
}

// QueueDepth publishes the pending backlog for a pool.
func (t *ToolWorkerMetrics) QueueDepth(pool string, depth int) {
	t.depth.WithLabelValues(pool).Set(float64(depth))
}

// WorkersConnected publishes how many instances a pool has.
func (t *ToolWorkerMetrics) WorkersConnected(pool string, n int) {
	t.connected.WithLabelValues(pool).Set(float64(n))
}

// AgentMetrics holds the agent monitoring collectors (P-162): run outcomes,
// step-count distribution, cost, guardrail violations, and approval
// decisions. Success rate, violation rate and approval rate are direct
// PromQL ratios over these counters; the alert rules in
// observability/alert-rules.yml treat them like any other signal (P-072).
type AgentMetrics struct {
	runs       *prometheus.CounterVec
	steps      *prometheus.HistogramVec
	cost       *prometheus.CounterVec
	violations *prometheus.CounterVec
	approvals  *prometheus.CounterVec
}

func newAgentMetrics() *AgentMetrics {
	return &AgentMetrics{
		runs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "agent",
			Name:      "runs_total",
			Help:      "Agent runs by capability and terminal status (succeeded, failed, expired, cancelled).",
		}, []string{"capability_id", "status"}),
		steps: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "agent",
			Name:      "run_steps",
			Help:      "Model turns per agent run.",
			Buckets:   []float64{1, 2, 3, 5, 8, 13, 21, 34, 55},
		}, []string{"capability_id"}),
		cost: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "agent",
			Name:      "cost_usd_total",
			Help:      "Agent run cost in USD, by capability.",
		}, []string{"capability_id"}),
		violations: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "agent",
			Name:      "violations_total",
			Help:      "Guardrail violations (unknown tool, invalid args, permission denied, invalid action), by capability and kind.",
		}, []string{"capability_id", "kind"}),
		approvals: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "agent",
			Name:      "approvals_total",
			Help:      "Human approval decisions on consequential tool calls, by capability and decision.",
		}, []string{"capability_id", "decision"}),
	}
}

// ObserveRun records one terminal run.
func (a *AgentMetrics) ObserveRun(capabilityID, status string, turns int, costUSD float64) {
	a.runs.WithLabelValues(capabilityID, status).Inc()
	a.steps.WithLabelValues(capabilityID).Observe(float64(turns))
	if costUSD > 0 {
		a.cost.WithLabelValues(capabilityID).Add(costUSD)
	}
}

// Violation counts one guardrail violation.
func (a *AgentMetrics) Violation(capabilityID, kind string) {
	a.violations.WithLabelValues(capabilityID, kind).Inc()
}

// Approval counts one approval decision.
func (a *AgentMetrics) Approval(capabilityID, decision string) {
	a.approvals.WithLabelValues(capabilityID, decision).Inc()
}

// NewMetrics constructs a Metrics with a private registry so AIForge's metrics
// never collide with other libraries registered on the default registry.
func NewMetrics() *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewGoCollector(), prometheus.NewProcessCollector(
		prometheus.ProcessCollectorOpts{Namespace: "aiforge"}))

	m := &Metrics{
		registry: reg,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "http",
			Name:      "requests_total",
			Help:      "Total HTTP requests by method, route, and status.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "http",
			Name:      "request_duration_seconds",
			Help:      "HTTP request latency in seconds.",
			Buckets:   prometheus.DefBuckets,
		}, []string{"method", "route"}),
		inflight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "http",
			Name:      "inflight_requests",
			Help:      "Number of in-flight HTTP requests.",
		}, []string{"method"}),
	}
	m.prediction = newPredictionMetrics()
	m.drift = newDriftMetrics()
	m.generative = newGenerativeMetrics()
	m.cost = newCostMetrics()
	m.agent = newAgentMetrics()
	m.toolWorker = newToolWorkerMetrics()
	reg.MustRegister(m.requests, m.duration, m.inflight)
	reg.MustRegister(m.prediction.requests, m.prediction.errors, m.prediction.latency)
	reg.MustRegister(m.drift.dataset, m.drift.prediction, m.drift.feature, m.drift.lastRun, m.drift.runs)
	reg.MustRegister(m.generative.filterHits)
	reg.MustRegister(m.cost.tokens, m.cost.cost, m.cost.budgetSpent, m.cost.budgetLimit)
	reg.MustRegister(m.agent.runs, m.agent.steps, m.agent.cost, m.agent.violations, m.agent.approvals)
	reg.MustRegister(m.toolWorker.jobs, m.toolWorker.duration, m.toolWorker.depth, m.toolWorker.connected)
	return m
}

// Middleware records request count, latency, and in-flight gauge. It must wrap
// the inner handler before response is written; status is captured via a
// statusWriter. route is the matched chi route pattern.
//
// The route label is read *after* the inner handler runs: chi fills the
// RouteContext's pattern while it routes, so reading it on the way in always
// yields an empty pattern and the label falls back to the raw URL path — one
// time series per distinct URL, i.e. per UUID on /deployments/{id}/....
func (m *Metrics) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			m.inflight.WithLabelValues(r.Method).Inc()
			defer m.inflight.WithLabelValues(r.Method).Dec()

			sw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)

			route := routeLabel(r)
			m.requests.WithLabelValues(r.Method, route, http.StatusText(sw.status)).Inc()
			m.duration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
		})
	}
}

// Handler returns the /metrics HTTP handler backed by the private registry.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{Registry: m.registry})
}

// unmatchedRoute is the label used when no chi route matched. Falling back to
// the raw path here would let anyone mint unbounded label values by requesting
// URLs that do not exist.
const unmatchedRoute = "unmatched"

// routeLabel returns the matched route pattern (chi.RoutePattern) so
// high-cardinality paths collapse to their template. Only valid once chi has
// routed the request — call it after the inner handler has run.
func routeLabel(r *http.Request) string {
	if rp := chiRoutePattern(r); rp != "" {
		return rp
	}
	return unmatchedRoute
}
