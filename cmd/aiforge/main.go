// Command aiforge is the entrypoint for the AIForge control plane. It
// currently supports the "serve" subcommand which starts the HTTP server
// with graceful shutdown on SIGINT/SIGTERM. Module wiring will be added in
// later plans as modules are implemented.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aiforge/aiforge/internal/modules/agent"
	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/ai_solution"
	"github.com/aiforge/aiforge/internal/modules/api_token"
	"github.com/aiforge/aiforge/internal/modules/audit"
	"github.com/aiforge/aiforge/internal/modules/budget"
	"github.com/aiforge/aiforge/internal/modules/capability_binding"
	"github.com/aiforge/aiforge/internal/modules/connector"
	"github.com/aiforge/aiforge/internal/modules/dataset"
	"github.com/aiforge/aiforge/internal/modules/deployment"
	"github.com/aiforge/aiforge/internal/modules/evaluation"
	"github.com/aiforge/aiforge/internal/modules/experiment"
	"github.com/aiforge/aiforge/internal/modules/feature_engineering"
	"github.com/aiforge/aiforge/internal/modules/featureflag"
	"github.com/aiforge/aiforge/internal/modules/finetune"
	"github.com/aiforge/aiforge/internal/modules/generative"
	"github.com/aiforge/aiforge/internal/modules/knowledge"
	"github.com/aiforge/aiforge/internal/modules/model_registry"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	"github.com/aiforge/aiforge/internal/modules/monitoring"
	"github.com/aiforge/aiforge/internal/modules/onboarding"
	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/platformadmin"
	"github.com/aiforge/aiforge/internal/modules/plugin"
	"github.com/aiforge/aiforge/internal/modules/prediction"
	"github.com/aiforge/aiforge/internal/modules/rbac"
	"github.com/aiforge/aiforge/internal/modules/retraining"
	"github.com/aiforge/aiforge/internal/modules/secretstore"
	"github.com/aiforge/aiforge/internal/modules/session"
	"github.com/aiforge/aiforge/internal/modules/subscription"
	"github.com/aiforge/aiforge/internal/modules/toolworker"
	"github.com/aiforge/aiforge/internal/modules/training"
	"github.com/aiforge/aiforge/internal/modules/user"
	"github.com/aiforge/aiforge/internal/modules/workflow"
	"github.com/aiforge/aiforge/internal/modules/workspace"
	"github.com/aiforge/aiforge/internal/pkg/auth"
	"github.com/aiforge/aiforge/internal/pkg/config"
	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
	"github.com/aiforge/aiforge/internal/pkg/logger"
	"github.com/aiforge/aiforge/internal/pkg/mailer"
	"github.com/aiforge/aiforge/internal/pkg/oauth"
	"github.com/aiforge/aiforge/internal/pkg/observability"
	"github.com/aiforge/aiforge/internal/pkg/queue"
	"github.com/aiforge/aiforge/internal/pkg/secret"
	"github.com/aiforge/aiforge/internal/pkg/storage"
	"github.com/aiforge/aiforge/internal/server"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "aiforge: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage(os.Stdout)
		return errors.New("no command provided")
	}

	switch args[0] {
	case "serve":
		return serve(args[1:])
	case "create-admin":
		return createAdmin(args[1:])
	case "healthcheck":
		return healthcheck(args[1:])
	case "-h", "--help", "help":
		printUsage(os.Stdout)
		return nil
	default:
		printUsage(os.Stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// healthcheck probes the local HTTP server and exits non-zero if it is not
// serving. It exists because the runtime image is `scratch`: there is no wget,
// no curl, no shell — this binary is the only executable in the container, so
// it has to be its own health probe. A compose healthcheck of
// `["CMD", "wget", ...]` cannot run at all there, and Docker reports the
// resulting failure as an unhealthy APP, which is a lie about a process that is
// serving fine.
func healthcheck(args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	addr := fs.String("addr", "http://localhost:8080/healthz", "health endpoint to probe")
	timeout := fs.Duration("timeout", 3*time.Second, "probe timeout")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, *addr, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: status %d", *addr, resp.StatusCode)
	}
	return nil
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	log := logger.New(cfg.LogLevel, os.Stdout)
	slog.SetDefault(log)

	log.Info("aiforge starting",
		"addr", cfg.HTTPAddr,
		"log_level", cfg.LogLevel,
		"shutdown_timeout", cfg.ShutdownTimeout,
		"db", cfg.DatabaseDSN != "",
		"otel", cfg.OTelEndpoint != "",
		"version", version,
	)

	ctx, stop := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Optional DB pool: when a DSN is configured, /readyz pings it so the
	// process reports not-ready until Postgres is reachable. Modules will use
	// this pool from P-010 onward.
	var pool *db.Pool
	var readyChecker func(context.Context) error
	var mountV1 func(chi.Router)
	var mountPublic func(chi.Router)
	var authMW func(http.Handler) http.Handler
	var auditSvc *audit.Service
	var workerStop func() error
	var batchWorkerStop func() error
	var historyClose func()
	var budgetClose func()
	var driftStop func()
	var retrainStop func()
	var connectorStop func()
	var workflowStop func()
	var workflowWorkerStop func() error
	var agentStop func()
	var toolWorkerStop func()
	var sessionStop func()
	var sessionClose func()

	// Prometheus metrics: always on; /metrics is exposed by the router. Built
	// before the module block so the prediction service can record per-
	// deployment operational metrics (P-070).
	metrics := observability.NewMetrics()

	if cfg.DatabaseDSN != "" {
		p, err := db.New(ctx, cfg.DatabaseDSN)
		if err != nil {
			return fmt.Errorf("db pool: %w", err)
		}
		pool = p
		readyChecker = func(c context.Context) error { return pool.Health(c) }
		log.Info("db pool ready")

		// Wire domain modules that depend on the pool. Each module registers
		// its own /api/v1 sub-routes via the mount callback.
		orgSvc := organization.NewService(organization.NewRepository(pool))
		wsSvc := workspace.NewService(workspace.NewRepository(pool))
		solSvc := ai_solution.NewService(ai_solution.NewRepository(pool))
		capSvc := ai_capability.NewService(ai_capability.NewRepository(pool))
		// AI Studio (P-147): generative capabilities created flat, auto-attached
		// to the workspace's system solution.
		capSvc.SetSolutionResolver(solutionResolver{svc: solSvc})
		bindingSvc := capability_binding.NewService(capability_binding.NewRepository(pool))
		tm := auth.New(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
		userSvc := user.NewService(user.NewRepository(pool), tm)
		// Email delivery (P-017/P-019): use the SMTP relay when AIFORGE_SMTP_HOST
		// is configured, otherwise fall back to the log-only sender (links appear
		// in the log, never delivered) so dev/CI keep working without creds.
		if cfg.SMTPHost != "" {
			from := cfg.SMTPFrom
			if from == "" {
				from = cfg.SMTPUsername
			}
			userSvc.SetMailer(mailer.NewSMTPSender(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword, from, cfg.SMTPAllowInsecure, log))
			log.Info("mailer: SMTP delivery enabled", "host", cfg.SMTPHost, "port", cfg.SMTPPort, "from", from, "allow_insecure", cfg.SMTPAllowInsecure)
		} else {
			userSvc.SetMailer(mailer.NewLogSender(log))
			log.Info("mailer: log-only sender (AIFORGE_SMTP_HOST unset) — email links are logged, not delivered")
		}
		userSvc.SetFrontendURL(cfg.FrontendURL)
		userSvc.SetPasswordResetTokenTTL(cfg.PasswordResetTokenTTL)
		userSvc.SetEmailVerificationTokenTTL(cfg.EmailVerificationTokenTTL)
		apiTokenSvc := api_token.NewService(api_token.NewRepository(pool))
		rbacSvc := rbac.NewService(rbac.NewRepository(pool))
		userSvc.SetRoleAssigner(rbacSvc)
		userSvc.SetOrgProvisioner(orgSelfServeProvisioner{})

		// Social login (P-016): wire the Google OIDC client only when enabled.
		// When off, the user service reports GoogleEnabled()=false, the social
		// routes 404, and password auth is untouched. Config validation already
		// guaranteed the credentials are present when the toggle is on.
		if cfg.SocialLoginEnabled {
			userSvc.SetGoogleOIDC(oauth.NewGoogleClient(oauth.Config{
				ClientID:     cfg.GoogleOAuthClientID,
				ClientSecret: cfg.GoogleOAuthClientSecret,
				RedirectURL:  cfg.GoogleOAuthRedirectURL,
			}))
			log.Info("social login enabled", "provider", "google")
		}
		orgSvc.SetAccessResolver(rbacSvc)

		// Subscription plans & entitlements (P-190): auto-subscribe new orgs to
		// the default plan and enforce per-plan resource-count limits at create
		// time. Wired by structural typing (each consumer declares its own
		// small QuotaGuard/OrgResolver) so subscription imports no consumer and
		// no consumer imports subscription.
		subscriptionSvc := subscription.NewService(subscription.NewRepository(pool))
		orgSvc.SetSubscriptionInitializer(subscriptionSvc)
		wsSvc.SetQuotaGuard(subscriptionSvc)
		solSvc.SetQuotaGuard(subscriptionSvc)
		solSvc.SetOrgResolver(workspaceOrgResolver{ws: wsSvc})
		capSvc.SetQuotaGuard(subscriptionSvc)
		capSvc.SetOrgResolver(solutionOrgResolver{sol: solSvc, ws: wsSvc})

		// Platform super-admin console (P-193): aggregate overview composed over
		// the org/user/subscription services by structural typing, so
		// platformadmin imports none of them.
		platformAdminSvc := platformadmin.NewService(platformOverviewCounters{
			org: orgSvc, user: userSvc, sub: subscriptionSvc,
		})

		auditSvc = audit.NewService(audit.NewRepository(pool), 0)
		auditSvc.SetLogger(log)

		// Feature flags (P-120): the "ship behind a flag, enable per org once
		// proven" substrate future enhancements gate on. In-process cache
		// (single-process monolith); swap for Redis when multi-replica.
		featureFlagSvc := featureflag.NewService(featureflag.NewRepository(pool))
		featureFlagSvc.SetLogger(log)

		// Object storage (P-030): S3-compatible client for dataset uploads. When
		// the endpoint is empty, the dataset service runs without storage and
		// upload/download return a clear configuration error.
		var storageClient *storage.Client
		if cfg.StorageEndpoint != "" && cfg.StorageAccessKey != "" {
			sc, err := storage.New(ctx, storage.Config{
				Endpoint:  cfg.StorageEndpoint,
				AccessKey: cfg.StorageAccessKey,
				SecretKey: cfg.StorageSecretKey,
				Bucket:    cfg.StorageBucket,
				Region:    cfg.StorageRegion,
				UseSSL:    cfg.StorageUseSSL,
			})
			if err != nil {
				return fmt.Errorf("storage client: %w", err)
			}
			storageClient = sc
			log.Info("storage client ready", "bucket", cfg.StorageBucket, "endpoint", cfg.StorageEndpoint)
		}
		maxUploadBytes := int64(cfg.DatasetUploadMaxMB) << 20
		var datasetStorage dataset.Storage
		if storageClient != nil {
			datasetStorage = storageClient
		}
		datasetSvc := dataset.NewService(dataset.NewRepository(pool), datasetStorage, maxUploadBytes)
		datasetSvc.SetVersionRepository(dataset.NewVersionRepository(pool))
		feSvc := feature_engineering.NewService(feature_engineering.NewRepository(pool), datasetSvc, 10)
		feSvc.SetVersionRepository(feature_engineering.NewVersionRepository(pool))
		if storageClient != nil {
			feSvc.SetStorage(storageClient)
		}

		// Onboarding sample seeder (P-018 rework): the user picks a sample template
		// on first login (POST /me/onboarding/template); this seeds exactly that
		// one solution/capability/dataset + materialized feature set. Wired by
		// structural typing (thin adapters below) so onboarding imports no domain
		// module. Requires object storage for dataset ingest + feature
		// materialization; without it the seed fails and the picker surfaces the error.
		onboardingSeeder := onboarding.NewSeeder(
			onboardingSolutionCreator{svc: solSvc},
			onboardingCapabilityCreator{svc: capSvc},
			onboardingDatasetIngestor{svc: datasetSvc},
			onboardingFeatureSetCreator{svc: feSvc},
		)
		onboardingSeeder.SetLogger(log)
		userSvc.SetOnboardingSeeder(onboardingSeederAdapter{seeder: onboardingSeeder})

		// Plugin system (P-122): org-scoped registry for algorithm/connector/
		// metric/transform extensions, run out-of-process in the isolated plugin
		// runtime. The runner defaults to the local stub (control plane only —
		// the k8s isolated runner is deferred with P-080's cluster); dispatch
		// into training/evaluation is wired below via structural-typing adapters
		// so those modules never import plugin.
		pluginSvc := plugin.NewService(plugin.NewRepository(pool))
		pluginSvc.SetLogger(log)
		pluginSvc.SetWorkspaceOrgLookup(&connectorWorkspaceOrgLookup{ws: wsSvc})
		// To run plugins for real, deploy the plugin-runner chart
		// (deploy/helm/plugin-runner) and swap the stub for the isolated k8s
		// runner once a JobLauncher is wired:
		//   pluginSvc.SetRunner(plugin.NewKubernetesRunner(
		//       plugin.KubernetesConfig{Namespace: "aiforge-plugins"}, launcher))

		// Training orchestration (P-040): queue + in-process worker. NATS is
		// used when configured; otherwise an in-process queue keeps the control
		// plane functional in dev/tests.
		var jobQueue queue.Queue = queue.NewInProcess()
		if cfg.NATSURL != "" {
			nq, err := queue.NewNATS(ctx, queue.NATSConfig{URL: cfg.NATSURL})
			if err != nil {
				return fmt.Errorf("nats queue: %w", err)
			}
			jobQueue = nq
			log.Info("nats queue ready", "url", cfg.NATSURL)
		}
		// P-041: dispatch to the Python training runtime over HTTP when
		// configured. Otherwise the in-process noop executor is used so the
		// orchestration can still be exercised without Python.
		var trainExec training.Executor
		if cfg.TrainingRuntimeURL != "" {
			trainExec = training.NewRemoteExecutor(cfg.TrainingRuntimeURL, &feVersionResolver{fe: feSvc},
				training.StorageConfig{
					Endpoint:  cfg.StorageEndpoint,
					AccessKey: cfg.StorageAccessKey,
					SecretKey: cfg.StorageSecretKey,
					Bucket:    cfg.StorageBucket,
					Region:    cfg.StorageRegion,
				})
			log.Info("training runtime configured", "url", cfg.TrainingRuntimeURL)
		}
		// Route plugin:<name> algorithms to the isolated plugin runtime (P-122);
		// everything else uses the built-in executor (Python runtime or dev noop).
		dispatchExec := &pluginDispatchExecutor{
			builtin:  trainExec,
			plugins:  pluginSvc,
			resolver: &feVersionResolver{fe: feSvc},
		}
		trainSvc := training.NewService(training.NewRepository(pool), jobQueue, dispatchExec, "jobs")
		expSvc := experiment.NewService(experiment.NewRepository(pool))
		trainSvc.SetRecorder(expSvc)
		modelSvc := model_registry.NewService(model_registry.NewRepository(pool))
		modelSvc.SetExperimentGetter(expSvc)
		modelSvc.SetFeatureSetVersionGetter(feSvc)
		// Evaluation pipeline (P-050): runs against the same Python runtime as
		// training; when the runtime URL is unset submissions fail cleanly at
		// run time while reads keep working.
		evalSvc := evaluation.NewService(evaluation.NewRepository(pool), true)
		evalSvc.SetModelSource(modelSvc)
		evalSvc.SetVersionSource(&evalVersionResolver{fe: feSvc})
		if cfg.TrainingRuntimeURL != "" {
			baseEvaluator := evaluation.NewRemoteEvaluator(cfg.TrainingRuntimeURL,
				evaluation.StorageConfig{
					Endpoint:  cfg.StorageEndpoint,
					AccessKey: cfg.StorageAccessKey,
					SecretKey: cfg.StorageSecretKey,
					Bucket:    cfg.StorageBucket,
					Region:    cfg.StorageRegion,
				})
			// Append usable metric plugins' named metrics to each report (P-122),
			// labelled with provenance so the acceptance gate's numbers are
			// auditable built-in vs plugin@version.
			evalSvc.SetEvaluator(&pluginMetricEvaluator{builtin: baseEvaluator, plugins: pluginSvc})
		}
		// Registry stages (P-052): publish gate + activation wiring.
		modelSvc.SetCapabilitySource(capSvc)
		modelSvc.SetReportSource(evalSvc)
		modelSvc.SetBindingService(bindingSvc)
		// Deployment service (P-060): provisions an inference runtime for a
		// production model version. The in-process provisioner verifies the
		// model artifact is present in object storage before marking the runtime
		// up; without storage it provisions unconditionally so dev still works.
		var artifactChecker deployment.ArtifactChecker
		if storageClient != nil {
			artifactChecker = storageArtifactChecker{c: storageClient}
		}
		deploySvc := deployment.NewService(deployment.NewRepository(pool),
			deployment.NewLocalProvisioner(artifactChecker))
		deploySvc.SetModelSource(modelSvc)
		deploySvc.SetCapabilitySource(capSvc)
		// Contract cross-check (P-089): a deployment whose capability contract
		// does not declare the source columns its derived features read would
		// serve a constant feature, silently. Refuse to start it.
		deploySvc.SetFeatureSetVersionSource(&deployFeatureSetResolver{fe: feSvc})
		// Derived capability lifecycle stage (P-198): the detail-page stepper
		// climbs as real work lands — a bound model → Trained, a running
		// deployment → Deployed — never by a manual button. Monitoring signal is
		// left nil for now (continuous; no cheap per-capability query yet).
		capSvc.SetStageSignals(
			capBindingLookup{bindings: bindingSvc},
			capDeploymentLookup{deps: deploySvc},
			nil,
		)
		// Prediction API (P-061): generates a contract-validated prediction route
		// per capability. The deployment service registers the route when a
		// deployment starts and removes it on stop/delete. The inference runtime
		// (P-062) is wired later via SetPredictor; until then predict validates
		// input then returns 503 MODEL_UNAVAILABLE.
		predictionSvc := prediction.NewService()
		predictionSvc.SetCapabilitySource(capSvc)
		predictionSvc.SetMetrics(metrics.Prediction())
		deploySvc.SetRouter(predictionSvc)
		// Inference runtime (P-062): dispatch classic predictions to the Python
		// runtime (same service as training/evaluation in the MVP monolith). The
		// predictor is a DispatchPredictor combining this ML backend with the
		// generative backend (P-141), wired below once model adapters exist; the
		// dispatcher routes each request on capability type. When the ML runtime is
		// unset, a classic predict validates input then returns 503.
		var mlPredictor prediction.Predictor
		if cfg.TrainingRuntimeURL != "" {
			mlPredictor = prediction.NewRemotePredictor(cfg.TrainingRuntimeURL,
				prediction.StorageConfig{
					Endpoint:  cfg.StorageEndpoint,
					AccessKey: cfg.StorageAccessKey,
					SecretKey: cfg.StorageSecretKey,
					Bucket:    cfg.StorageBucket,
					Region:    cfg.StorageRegion,
				})
		}
		// Prediction history (P-063): async writer records each served
		// prediction off the request path; a retention sweep prunes old rows.
		historySvc := prediction.NewHistoryService(prediction.NewHistoryRepository(pool),
			cfg.PredictionHistoryBuffer, cfg.PredictionHistoryRetention)
		historySvc.SetLogger(log)
		predictionSvc.SetHistoryRecorder(historySvc)
		historyStop := historySvc.StartRetention(cfg.PredictionHistoryCleanupInterval)
		historyClose = func() {
			historyStop()
			historySvc.Close()
		}
		if cfg.TrainingWorkerEnabled {
			if wstop, err := trainSvc.StartWorker(); err != nil {
				log.Warn("training worker start failed", "err", err)
			} else {
				workerStop = wstop
				log.Info("training worker started")
			}
		}
		// Batch prediction (P-081): async scoring jobs. They share the queue with
		// training but on their own subject, so batch throughput and real-time
		// latency do not contend (docs/15). The job's serving deployment is read
		// from the same live route registry the real-time endpoint dispatches
		// against. Without storage or a runtime, Submit rejects rather than
		// accepting a job that could never produce a result file.
		batchSvc := prediction.NewBatchService(prediction.NewBatchRepository(pool),
			predictionSvc.BatchRegistry(), jobQueue, "batch-predictions")
		batchSvc.SetMaxInputBytes(int64(cfg.BatchInputMaxMB) << 20)
		if storageClient != nil {
			batchSvc.SetStore(storageClient)
		}
		if cfg.TrainingRuntimeURL != "" {
			batchSvc.SetBatchPredictor(prediction.NewRemoteBatchPredictor(cfg.TrainingRuntimeURL,
				prediction.StorageConfig{
					Endpoint:  cfg.StorageEndpoint,
					AccessKey: cfg.StorageAccessKey,
					SecretKey: cfg.StorageSecretKey,
					Bucket:    cfg.StorageBucket,
					Region:    cfg.StorageRegion,
				}))
		}
		if cfg.BatchPredictionWorkerEnabled {
			if bstop, err := batchSvc.StartBatchWorker(); err != nil {
				log.Warn("batch prediction worker start failed", "err", err)
			} else {
				batchWorkerStop = bstop
				log.Info("batch prediction worker started")
			}
		}
		// Monitoring UI (P-108): read-only proxy over Prometheus/Alertmanager.
		// Clients built from an empty URL are valid — Metrics/Alerts then return
		// 503 MONITORING_UNAVAILABLE instead of the module being unmountable.
		monitoringSvc := monitoring.NewService(
			monitoring.NewPrometheusClient(cfg.PrometheusURL),
			monitoring.NewAlertmanagerClient(cfg.AlertmanagerURL),
			cfg.GrafanaURL, cfg.GrafanaDashboardUID)
		// Drift detection (P-082): compares each running deployment's recent
		// inputs and predictions against the training distribution frozen in the
		// model's dataset version. Scores are published as Prometheus gauges, so
		// the P-072 alert rules fire and route them like any other signal.
		// Without object storage there is no training CSV to bin, so the
		// scheduler stays off and the endpoints return 503.
		driftSvc := monitoring.NewDriftService(monitoring.NewDriftRepository(pool),
			cfg.DriftWindow, cfg.DriftMinSamples)
		driftSvc.SetLogger(log)
		driftSvc.SetInterval(cfg.DriftInterval)
		driftSvc.SetDeploymentSource(&driftDeploymentSource{svc: deploySvc})
		driftSvc.SetBaselineSource(&driftBaselineSource{models: modelSvc, fe: feSvc, datasets: datasetSvc})
		driftSvc.SetCapabilitySource(&driftCapabilitySource{caps: capSvc})
		driftSvc.SetSampleSource(&driftSampleSource{history: historySvc})
		driftSvc.SetMetrics(&driftMetricsRecorder{m: metrics.Drift()})
		if storageClient != nil {
			driftSvc.SetStore(storageClient)
		}
		driftStop = driftSvc.StartScheduler()

		// Retraining (P-083): manual, scheduled and drift-triggered runs through
		// the *existing* training → evaluation → acceptance gate → promotion
		// pipeline. Promotion goes through model_registry.Publish, which re-runs
		// the P-051 gate, so automation cannot ship a model the gate rejects.
		retrainSvc := retraining.NewService(retraining.NewRepository(pool))
		retrainSvc.SetLogger(log)
		retrainSvc.SetSweepInterval(cfg.RetrainingSweepInterval)
		retrainSvc.SetActiveModelSource(&retrainActiveModelSource{bindings: bindingSvc, models: modelSvc})
		retrainSvc.SetCapabilitySource(capSvc)
		retrainSvc.SetFeatureSetSource(&retrainFeatureSetSource{fe: feSvc})
		retrainSvc.SetTrainingSource(&retrainTrainingSource{train: trainSvc})
		retrainSvc.SetExperimentSource(&retrainExperimentSource{exps: expSvc})
		retrainSvc.SetEvaluationSource(&retrainEvaluationSource{evals: evalSvc})
		retrainSvc.SetRegistrySource(&retrainRegistrySource{models: modelSvc})
		retrainSvc.SetDriftSource(&retrainDriftSource{deployments: deploySvc, drift: driftSvc})
		retrainSvc.SetNotifier(retrainLogNotifier{log: log})
		retrainStop = retrainSvc.StartScheduler()

		// Central secret store (P-148): named, typed, org-scoped secrets sealed
		// once under their own key and referenced by id from model adapters and
		// connectors, instead of each resource carrying its own inline copy.
		// Additive: the inline secret_ciphertext paths below keep working
		// unchanged for a resource that never sets secret_id.
		secretSvc := secretstore.NewService(secretstore.NewRepository(pool))
		secretSvc.SetLogger(log)
		if secretBox, err := secret.NewBoxFromBase64(cfg.SecretStoreKey); err != nil {
			return fmt.Errorf("secret store key: %w", err)
		} else if secretBox != nil {
			secretSvc.SetCipher(secretBox)
			log.Info("secret store encryption enabled")
		}

		// Connectors (P-085): pull external Postgres/MySQL tables and S3 CSV
		// objects into dataset versions, on demand or on a schedule. Connection
		// secrets are sealed with AES-256-GCM before they touch the DB; without a
		// key configured, connectors that need a credential are refused at create
		// time rather than stored in the clear. Without object storage there is no
		// dataset sink, so Sync/scheduler stay off and the endpoints return 503.
		connectorSvc := connector.NewService(connector.NewRepository(pool))
		connectorSvc.SetLogger(log)
		connectorSvc.SetSweepInterval(cfg.ConnectorSyncInterval)
		connectorSvc.UseDefaultAdapters()
		connectorSvc.SetSecretStore(secretSvc)
		connectorSvc.SetWorkspaceOrgLookup(&connectorWorkspaceOrgLookup{ws: wsSvc})
		if secretBox, err := secret.NewBoxFromBase64(cfg.ConnectorSecretKey); err != nil {
			return fmt.Errorf("connector secret key: %w", err)
		} else if secretBox != nil {
			connectorSvc.SetCipher(secretBox)
			log.Info("connector secret encryption enabled")
		}
		if storageClient != nil {
			connectorSvc.SetSink(&connectorDatasetSink{ds: datasetSvc})
			// Plugin-backed connector source (P-122): a connector of type "plugin"
			// pulls via user code in the isolated plugin runtime; the object it
			// produces is read back from storage and ingested like any other CSV.
			// Requires object storage (the plugin's output lands there).
			connectorSvc.SetAdapter(connector.TypePlugin,
				connector.NewPluginAdapter(pluginConnectorFetcher{plugins: pluginSvc}, storageClient))
		}
		connectorStop = connectorSvc.StartScheduler()

		// LLM model adapter registry (P-140): the neutral registry that lets open-
		// and closed-weight models back generative capabilities (P-141) side by
		// side. Provider API keys are sealed with AES-256-GCM before they touch the
		// DB; without a key configured, closed-provider adapters are refused at
		// create time rather than stored in the clear.
		modelAdapterSvc := modeladapter.NewService(modeladapter.NewRepository(pool))
		modelAdapterSvc.SetLogger(log)
		modelAdapterSvc.SetSecretStore(secretSvc)
		if secretBox, err := secret.NewBoxFromBase64(cfg.ModelAdapterSecretKey); err != nil {
			return fmt.Errorf("model adapter secret key: %w", err)
		} else if secretBox != nil {
			modelAdapterSvc.SetCipher(secretBox)
			log.Info("model adapter secret encryption enabled")
		}

		// Secret store reference-count guard: a secret cannot be deleted while
		// either consumer still references it by id (P-148 delete guard).
		secretSvc.AddReferenceCounter(modelAdapterSvc)
		secretSvc.AddReferenceCounter(connectorSvc)

		// Generative capabilities (P-141): versioned prompts + the generative
		// serving path. Prompts are validated against the capability contract at
		// save; activating one registers the serving route so the SAME
		// POST /predict/{capability} endpoint answers it. The generative predictor
		// resolves the pinned adapter (P-140) and renders the active prompt; the
		// dispatch predictor routes requests to it on capability type.
		genRepo := generative.NewRepository(pool)
		generativeSvc := generative.NewService(genRepo)
		generativeSvc.SetLogger(log)
		generativeSvc.SetCapabilitySource(capSvc)
		generativeSvc.SetRouteRegistrar(predictionSvc)
		generativeSvc.SetPinSource(genPinSource{ma: modelAdapterSvc})
		generativeSvc.SetModelResolver(modelAdapterSvc)

		// Generative evaluation & safety (P-142): golden-set + structural/similarity
		// + optional LLM-judge scoring that produces NAMED numeric metrics, fed to
		// the unchanged P-051 acceptance gate. Activating a prompt version runs that
		// gate (generativeSvc.SetGate), so a version that fails its golden set — or
		// was never evaluated — cannot serve. The same module's content filter
		// withholds unsafe output on the serving path and meters the hit.
		genEvalSvc := generative.NewEvalService(generative.NewEvalRepository(pool), genRepo)
		genEvalSvc.SetLogger(log)
		genEvalSvc.SetCapabilitySource(capSvc)
		genEvalSvc.SetModelResolver(modelAdapterSvc)
		genEvalSvc.SetJudgeResolver(judgeResolver{ma: modelAdapterSvc})
		generativeSvc.SetGate(genEvalSvc)

		generativePredictor := generative.NewPredictor(genRepo, modelAdapterSvc)
		generativePredictor.SetLogger(log)
		generativePredictor.SetFilterSource(genEvalSvc)
		generativePredictor.SetSafetyMetrics(metrics.Generative())
		generativePredictor.SetPricingSource(modelAdapterSvc)

		// Embeddings store & RAG (P-143): workspace-scoped knowledge sources are
		// ingested (chunk -> embed -> store) into pgvector and retrieved as part of
		// a generative capability version. The retriever embeds the query with the
		// source's pinned embedding model, searches the pinned source version, and
		// hands the generative predictor a context block to inject plus the chunk
		// lineage recorded in prediction history. Retrieval never crosses a
		// workspace (the capability's workspace must match the source's).
		//
		// P-203 adds a FILE origin (the original bytes are kept in object
		// storage so a re-ingest needs no re-upload and a citation has a link),
		// a lexical retrieval pass and neighbour expansion. Both retrieval
		// additions are per-binding opt-ins defaulting off, so a capability
		// bound before P-203 keeps returning exactly the same chunks.
		knowledgeSvc := knowledge.NewService(knowledge.NewRepository(pool))
		knowledgeSvc.SetLogger(log)
		knowledgeSvc.SetEmbeddingResolver(modelAdapterSvc)
		knowledgeSvc.SetCapabilityWorkspace(capSvc)
		knowledgeSvc.SetWorkspaceOrg(&connectorWorkspaceOrgLookup{ws: wsSvc})
		knowledgeSvc.SetRAGConfig(knowledge.RAGConfig{
			SearchLimit:            cfg.RAGSearchLimit,
			ContextWindow:          cfg.RAGContextWindow,
			MaxContextChunks:       cfg.RAGMaxContextChunks,
			ComprehensiveWindow:    cfg.RAGComprehensiveWindow,
			ComprehensiveMaxChunks: cfg.RAGComprehensiveMaxChunks,
		})
		if storageClient != nil {
			knowledgeSvc.SetObjectStore(knowledgeStore{c: storageClient})
		}
		generativePredictor.SetRetriever(knowledgeSvc)

		predictionSvc.SetPredictor(prediction.NewDispatchPredictor(mlPredictor, generativePredictor))

		// Token & cost accounting + budgets (P-145): generative inference is metered
		// spend. Every generative prediction books its tokens + USD cost (async),
		// and a capability/org whose monthly budget is exhausted is hard-stopped
		// with the standard 429 by a cheap synchronous pre-serving check. The org of
		// a capability is resolved via its model-adapter pin (P-140).
		budgetSvc := budget.NewService(budget.NewRepository(pool))
		budgetSvc.SetLogger(log)
		budgetSvc.SetOrgResolver(modelAdapterSvc)
		budgetSvc.SetMetrics(metrics.Cost())
		predictionSvc.SetBudgetGuard(budgetSvc)
		budgetClose = budgetSvc.Close

		// LLM fine-tuning (P-144): two paths, one lifecycle. The self-hosted path
		// dispatches a LoRA/QLoRA job to the Python training runtime; the provider
		// path submits to a provider fine-tune API (deferred here — it needs a
		// FineTuner-capable model adapter and provider creds, so provider submits
		// 500 until wired, but the consent gate still enforces 403 without consent
		// first). A finished job records its result model; the operator creates a
		// model adapter for it, pins it, and evaluates it through the existing
		// generative gate — no new promotion path. Fine-tune cost draws down the
		// same org budget generative inference does (P-145).
		finetuneSvc := finetune.NewService(finetune.NewRepository(pool))
		finetuneSvc.SetLogger(log)
		finetuneSvc.SetCapabilitySource(capSvc)
		finetuneSvc.SetCostGuard(&finetuneBudgetGuard{budget: budgetSvc})
		if cfg.TrainingRuntimeURL != "" {
			finetuneSvc.SetRunner(finetune.PathSelfHosted,
				finetune.NewSelfHostedRunner(cfg.TrainingRuntimeURL, nil))
		}

		// AI Workflow engine (P-121): compose deployed capabilities into a DAG
		// that solves a larger business process. It owns no compute plane — a
		// capability step calls the same contract-validated prediction path the
		// real-time endpoint uses, and an external action step calls a connector.
		// The definition is validated at save (P-089 philosophy) and again at
		// trigger (to catch a contract that changed since save); a run pins its
		// version and each capability's active deployment at start.
		workflowSvc := workflow.NewService(workflow.NewRepository(pool), jobQueue, "workflow-runs")
		workflowSvc.SetLogger(log)
		workflowSvc.SetSweepInterval(cfg.WorkflowSweepInterval)
		workflowSvc.SetCapabilitySource(capSvc)
		workflowSvc.SetDeploymentResolver(&workflowDeploymentResolver{pred: predictionSvc})
		workflowSvc.SetPredictor(&workflowPredictor{pred: predictionSvc})
		workflowSvc.SetConnectorSource(&workflowConnectorSource{conns: connectorSvc})
		// External actions are logged, not yet dispatched: P-085 connectors are
		// inbound data sources, so an outbound "create work order" connector type
		// is post-MVP. The logging executor lets a predict→action workflow run
		// end-to-end without inventing a side effect that cannot be undone.
		workflowSvc.SetExternalActionExecutor(workflowLogExternalExecutor{log: log})
		workflowSvc.SetNotifier(workflowLogNotifier{log: log})
		if cfg.WorkflowWorkerEnabled {
			if wstop, err := workflowSvc.StartWorker(); err != nil {
				log.Warn("workflow worker start failed", "err", err)
			} else {
				workflowWorkerStop = wstop
				log.Info("workflow worker started")
			}
		}
		workflowStop = workflowSvc.StartScheduler()

		// Agent tool registry (P-160): org-scoped, typed, side-effect-classified
		// tools with a per-capability allowlist. Dispatch runs on the control
		// plane: allowlist → arg schema → RBAC permission → side-effect gate →
		// backing, in that order; the model runtime only ever proposes a call.
		agentToolSvc := agenttool.NewService(agenttool.NewRepository(pool))
		agentToolSvc.SetLogger(log)
		capScopeResolver := &capabilityScopeResolver{caps: capSvc, sols: solSvc, ws: wsSvc}
		agentToolSvc.SetOrgResolver(capScopeResolver)
		agentToolSvc.SetPermissionChecker(rbacSvc)
		agentToolSvc.SetPredictor(&agentToolPredictor{pred: predictionSvc})
		agentToolSvc.SetDatasetStatsSource(&agentDatasetStats{ds: datasetSvc})
		// knowledge_search (P-203): ONE tool searches ONE pinned source, so the
		// document an agent may read is configuration, never a filter argument
		// the model has to guess. The workspace is re-checked inside knowledge
		// on every call.
		agentToolSvc.SetDocumentSearcher(knowledgeSvc)
		agentToolSvc.SetConnectorSyncer(&agentConnectorSyncer{conns: connectorSvc})
		// Webhook transport (P-206): the signing secret lives in the central
		// store, so it rotates without re-registering a single tool, and an
		// unsigned webhook — an open door onto the developer's business code —
		// cannot be configured at all.
		agentToolSvc.SetSecretSource(secretSvc)
		// Plugin-backed tools resolve at save; execution waits for the plugin
		// runtime's tool op (the P-144 "seam enforced, backend pending" posture).

		// Tool workers (P-201): the `external` backing. The developer's own
		// process long-polls for jobs and executes them on THEIR infrastructure
		// — Pradra never holds their code and never dials them, which is what
		// makes this work behind NAT, in a private VPC, and on a self-host box.
		// The four dispatch gates above are unchanged; only execute() gained a
		// case. The two services know each other only by method shape.
		toolWorkerSvc := toolworker.NewService(toolworker.NewRepository(pool))
		toolWorkerSvc.SetLogger(log)
		toolWorkerSvc.SetToolRegistry(agentToolSvc)
		toolWorkerSvc.SetMetrics(metrics.ToolWorker())
		agentToolSvc.SetExternalInvoker(toolWorkerSvc)
		agentToolSvc.SetWorkerPoolLookup(toolWorkerSvc)
		toolWorkerStop = toolWorkerSvc.StartReaper()

		// Agent runtime (P-161) + evaluation (P-162): the `agent` capability
		// type. The loop runs against the capability's pinned adapter (P-140) —
		// the same posture as generative serving — with tool calls dispatched
		// through the registry above. Spend draws down the shared P-145 budgets;
		// activation is gated on the golden-goal evaluation (P-051 shape).
		agentSvc := agent.NewService(agent.NewRepository(pool))
		agentSvc.SetLogger(log)
		agentSvc.SetCapabilitySource(capSvc)
		agentSvc.SetScopeResolver(capScopeResolver)
		agentSvc.SetModelResolver(modelAdapterSvc)
		agentSvc.SetPricingSource(modelAdapterSvc)
		agentSvc.SetToolDispatcher(agentToolSvc)
		agentSvc.SetCostGuard(&agentBudgetGuard{budget: budgetSvc})
		agentSvc.SetMetrics(metrics.Agent())
		agentSvc.SetTracer(otelSpanTracer{})
		agentSvc.SetNotifier(agentLogNotifier{log: log})
		agentEvalSvc := agent.NewEvalService(agent.NewEvalRepository(pool), agentSvc)
		agentEvalSvc.SetLogger(log)
		agentSvc.SetGate(agentEvalSvc)
		agentStop = agentSvc.StartScheduler()

		// Conversation sessions (P-204): the primitive both serving paths were
		// missing. A session owns the transcript; the generative predict path and
		// the agent loop are its collaborators, so a turn is recorded exactly once
		// no matter which endpoint the caller used. Without a session_id both paths
		// are untouched — that is the P-200 D5 guarantee, and it is why the session
		// branches in each are guarded on a non-nil id rather than on a flag.
		//
		// Two limits bound replay together (message count AND characters) because
		// either alone fails in the opposite direction; the rolling summary is
		// regenerated off the request path and its failure costs distant memory,
		// never the turn. Summarization spends tokens on the capability's own
		// pinned model, so it books against the same P-145 budget as inference:
		// there is no cost path that escapes the budget.
		sessionSvc := session.NewService(session.NewRepository(pool))
		sessionSvc.SetLogger(log)
		sessionSvc.SetCapabilitySource(capSvc)
		sessionSvc.SetScopeResolver(capScopeResolver)
		sessionSvc.SetLimits(session.Limits{
			MaxMessages: cfg.SessionMaxContextMessages,
			MaxChars:    cfg.SessionMaxContextChars,
			MinMessages: cfg.SessionMinContextMessages,
		})
		sessionSvc.SetRetention(session.RetentionConfig{
			DigestTTL:  cfg.SessionDigestRetention,
			IdleTTL:    cfg.SessionIdleRetention,
			PurgeAfter: cfg.SessionPurgeAfter,
			Interval:   cfg.SessionRetentionInterval,
			BatchSize:  cfg.SessionRetentionBatch,
		})
		sessionSvc.SetSummarizer(modelAdapterSvc, modelAdapterSvc, &agentBudgetGuard{budget: budgetSvc})
		predictionSvc.SetConversationStore(&sessionConversationStore{sess: sessionSvc})
		agentSvc.SetConversation(&agentConversation{sess: sessionSvc})
		sessionSvc.SetResponder(&sessionResponder{
			caps:  capSvc,
			pred:  predictionSvc,
			agent: agentSvc,
		})
		sessionStop = sessionSvc.StartRetention()
		sessionClose = sessionSvc.CloseSummarizer

		verifier := func(ctx context.Context, token string) (httpserver.Principal, error) {
			// API token branch (P-013): tokens branded "aif_..." are looked up by
			// SHA-256 hash; everything else is treated as a JWT access token.
			if strings.HasPrefix(token, api_token.TokenBrand) {
				uid, scopes, err := apiTokenSvc.Authenticate(ctx, token)
				if err != nil {
					return httpserver.Principal{}, err
				}
				s := make([]string, 0, len(scopes))
				for _, sc := range scopes {
					s = append(s, string(sc))
				}
				return httpserver.Principal{UserID: uid.String(), Scopes: s}, nil
			}
			claims, err := tm.Verify(token)
			if err != nil {
				return httpserver.Principal{}, err
			}
			if claims.TokenType != auth.TokenAccess {
				return httpserver.Principal{}, errors.New("not an access token")
			}
			return httpserver.Principal{UserID: claims.Subject}, nil
		}
		authMW = httpserver.Auth(verifier)
		mountV1 = func(r chi.Router) {
			user.MountPublicRoutes(r, userSvc)
			organization.MountRoutesWithAuthz(r, orgSvc, rbacSvc)
			workspace.MountRoutesWithAuthz(r, wsSvc, rbacSvc)
			ai_solution.MountRoutes(r, solSvc)
			ai_capability.MountRoutes(r, capSvc)
			capability_binding.MountRoutes(r, bindingSvc)
			dataset.MountRoutes(r, datasetSvc)
			feature_engineering.MountRoutes(r, feSvc)
			training.MountRoutes(r, trainSvc)
			experiment.MountRoutes(r, expSvc)
			model_registry.MountRoutes(r, modelSvc)
			evaluation.MountRoutes(r, evalSvc)
			deployment.MountRoutes(r, deploySvc)
			prediction.MountBatchRoutes(r, batchSvc)
			prediction.MountRoutes(r, predictionSvc)
			prediction.MountHistoryRoutes(r, historySvc)
			monitoring.MountRoutes(r, monitoringSvc)
			monitoring.MountDriftRoutes(r, driftSvc)
			retraining.MountRoutes(r, retrainSvc)
			connector.MountRoutes(r, connectorSvc)
			modeladapter.MountRoutes(r, modelAdapterSvc, rbacSvc)
			secretstore.MountRoutes(r, secretSvc, rbacSvc)
			generative.MountRoutes(r, generativeSvc)
			generative.MountEvalRoutes(r, genEvalSvc)
			knowledge.MountRoutes(r, knowledgeSvc)
			budget.MountRoutes(r, budgetSvc, rbacSvc)
			subscription.MountRoutes(r, subscriptionSvc, rbacSvc)
			plugin.MountRoutes(r, pluginSvc, rbacSvc)
			finetune.MountRoutes(r, finetuneSvc, rbacSvc)
			workflow.MountRoutes(r, workflowSvc)
			agenttool.MountRoutes(r, agentToolSvc, rbacSvc)
			toolworker.MountRoutes(r, toolWorkerSvc, rbacSvc)
			agent.MountRoutes(r, agentSvc, agentEvalSvc)
			session.MountRoutes(r, sessionSvc)
			user.MountProtectedRoutes(r, userSvc)
			user.MountAdminRoutes(r, userSvc, rbacSvc)
			platformadmin.MountRoutes(r, platformAdminSvc, rbacSvc)
			api_token.MountRoutes(r, apiTokenSvc)
			rbac.MountRoutes(r, rbacSvc, rbacSvc)
			audit.MountRoutes(r, auditSvc, rbacSvc)
			featureflag.MountRoutes(r, featureFlagSvc, rbacSvc)
		}
		authMW = httpserver.Auth(verifier)
	}

	// Tracer: OTLP exporter when an endpoint is configured, else no-op.
	tracerShutdown, err := observability.SetupTracer(ctx, observability.TracerOptions{
		Endpoint:    cfg.OTelEndpoint,
		ServiceName: "aiforge",
		SampleRatio: cfg.OTelSampleRatio,
	})
	if err != nil {
		return fmt.Errorf("otel setup: %w", err)
	}

	handler := otelhttp.NewHandler(
		server.NewWithOpts(server.Options{
			ReadyChecker:   readyChecker,
			Metrics:        metrics,
			RateLimitRPS:   20,
			RateLimitBurst: 40,
			MountV1:        mountV1,
			MountPublic:    mountPublic,
			Auth:           authMW,
			Audit:          audit.Middleware(auditSvc),
		}),
		"aiforge",
	)

	srv := httpserver.New(httpserver.Options{
		Addr:            cfg.HTTPAddr,
		Handler:         handler,
		ShutdownTimeout: cfg.ShutdownTimeout,
		Logger:          log,
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start()
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		log.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Stop(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		if auditSvc != nil {
			auditSvc.Close()
		}
		if workerStop != nil {
			_ = workerStop()
		}
		if batchWorkerStop != nil {
			_ = batchWorkerStop()
		}
		// Stop the drift sweep before the pool closes: a run in flight holds a
		// DB connection and a storage read.
		if driftStop != nil {
			driftStop()
		}
		// Same for the retraining sweep. An in-flight run's pipeline goroutine
		// is bounded by its own timeout and simply fails if the pool is gone;
		// the run row records that, which is the point of persisting failures.
		if retrainStop != nil {
			retrainStop()
		}
		// Stop the connector sweep before the pool closes: an in-flight sync holds
		// a DB connection and an external source connection.
		if connectorStop != nil {
			connectorStop()
		}
		// Stop the workflow scheduler and run worker before the pool closes: an
		// in-flight run holds a DB connection and may be mid external call.
		if workflowStop != nil {
			workflowStop()
		}
		if workflowWorkerStop != nil {
			_ = workflowWorkerStop()
		}
		// Stop the agent approval-expiry sweep before the pool closes.
		if toolWorkerStop != nil {
			toolWorkerStop()
		}
		if agentStop != nil {
			agentStop()
		}
		// Stop the session retention sweep, then drain in-flight summary
		// regenerations, before the pool closes.
		if sessionStop != nil {
			sessionStop()
		}
		if sessionClose != nil {
			sessionClose()
		}
		// Flush pending prediction history before the pool closes.
		if historyClose != nil {
			historyClose()
		}
		// Flush pending budget spend before the pool closes.
		if budgetClose != nil {
			budgetClose()
		}
		if pool != nil {
			pool.Close()
		}
		if err := tracerShutdown(shutdownCtx); err != nil {
			log.Warn("otel tracer shutdown error", "err", err)
		}
		log.Info("aiforge stopped")
		return nil
	}
}

// feVersionResolver adapts the feature engineering service to the training
// module's VersionResolver interface by extracting the storage key + config
// (target column, problem type) from a materialized feature set version.
type feVersionResolver struct {
	fe interface {
		GetVersion(ctx context.Context, id uuid.UUID) (*feature_engineering.FeatureSetVersion, error)
	}
}

func (r *feVersionResolver) ResolveFeatureSetVersion(ctx context.Context, fsvID uuid.UUID) (training.FeatureSetVersionRef, error) {
	v, err := r.fe.GetVersion(ctx, fsvID)
	if err != nil {
		return training.FeatureSetVersionRef{}, err
	}
	ref := training.FeatureSetVersionRef{StorageKey: v.StorageKey}
	if tc, ok := v.ConfigSnapshot["target_column"].(string); ok {
		ref.TargetColumn = tc
	}
	if pt, ok := v.ConfigSnapshot["problem_type"].(string); ok {
		ref.ProblemType = pt
	}
	// Carry the frozen derived-feature program into the training job so it ends
	// up in the model artifact and the serving path can replay it (P-088).
	ref.Transforms = v.TransformProgram
	return ref, nil
}

// deployFeatureSetResolver adapts the feature engineering service to the
// deployment module's FeatureSetVersionSource interface, exposing only the
// frozen derived-feature program so the deployment contract cross-check
// (P-089) can see which source columns a model's features read.
type deployFeatureSetResolver struct {
	fe interface {
		GetVersion(ctx context.Context, id uuid.UUID) (*feature_engineering.FeatureSetVersion, error)
	}
}

func (r *deployFeatureSetResolver) TransformProgram(ctx context.Context, fsvID uuid.UUID) (map[string]any, error) {
	v, err := r.fe.GetVersion(ctx, fsvID)
	if err != nil {
		return nil, err
	}
	return v.TransformProgram, nil
}

// evalVersionResolver adapts the feature engineering service to the
// evaluation module's VersionSource interface (same extraction as the
// training resolver, different ref type to keep the modules decoupled).
type evalVersionResolver struct {
	fe interface {
		GetVersion(ctx context.Context, id uuid.UUID) (*feature_engineering.FeatureSetVersion, error)
	}
}

func (r *evalVersionResolver) ResolveFeatureSetVersion(ctx context.Context, fsvID uuid.UUID) (evaluation.FeatureSetVersionRef, error) {
	v, err := r.fe.GetVersion(ctx, fsvID)
	if err != nil {
		return evaluation.FeatureSetVersionRef{}, err
	}
	ref := evaluation.FeatureSetVersionRef{StorageKey: v.StorageKey}
	if tc, ok := v.ConfigSnapshot["target_column"].(string); ok {
		ref.TargetColumn = tc
	}
	if pt, ok := v.ConfigSnapshot["problem_type"].(string); ok {
		ref.ProblemType = pt
	}
	return ref, nil
}

// defaultWorkspaceName/Slug: the workspace self-serve registration (P-109)
// creates inside the new organization, so the user lands with somewhere to
// work immediately instead of an empty org. Slug uniqueness is scoped per
// organization, and every registration creates a brand-new organization, so a
// fixed slug is always available.
const (
	defaultWorkspaceName = "Default"
	defaultWorkspaceSlug = "default"
)

// orgSelfServeProvisioner adapts the organization, rbac, and workspace
// modules to the user module's OrgProvisioner interface (P-109): creates the
// organization active, grants org_admin, and creates a default workspace, all
// within the caller's transaction, so self-serve registration is atomic
// without the user module depending on rbac/workspace directly.
type orgSelfServeProvisioner struct{}

func (orgSelfServeProvisioner) ProvisionTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID, name, slug string) (*organization.Organization, *workspace.Workspace, error) {
	org, err := organization.CreateActiveTx(ctx, tx, organization.CreateInput{Name: name, Slug: slug, Config: map[string]any{}})
	if err != nil {
		return nil, nil, err
	}
	if err := rbac.AssignOrgAdminTx(ctx, tx, userID, org.ID); err != nil {
		return nil, nil, err
	}
	ws, err := workspace.CreateTx(ctx, tx, workspace.CreateWorkspaceInput{
		OrganizationID: org.ID, Name: defaultWorkspaceName, Slug: defaultWorkspaceSlug, Config: map[string]any{},
	})
	if err != nil {
		return nil, nil, err
	}
	// Auto-subscribe the new org to the default plan within the same
	// transaction (P-190), so registration is atomic: org + org_admin +
	// workspace + subscription all commit or none do.
	if err := subscription.EnsureDefaultTx(ctx, tx, org.ID); err != nil {
		return nil, nil, err
	}
	return org, ws, nil
}

// --- onboarding seeder adapters (P-018) --------------------------------------
// Each adapts a domain service to one of onboarding's port interfaces by
// method-shape, translating the primitive DTOs onboarding declares
// (AcceptanceRule, FeatureSpec) into the domain types, so the onboarding module
// imports no domain module.

func onboardingOwner(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

// onboardingSeederAdapter satisfies user.OnboardingSeeder over *onboarding.Seeder,
// translating onboarding.SeedResult into user.SeededTemplate so neither module
// imports the other (P-018 rework).
type onboardingSeederAdapter struct{ seeder *onboarding.Seeder }

func (a onboardingSeederAdapter) KnownTemplate(key string) bool {
	_, ok := onboarding.TemplateByKey(key)
	return ok
}

func (a onboardingSeederAdapter) SeedTemplate(ctx context.Context, workspaceID, userID uuid.UUID, key string) (user.SeededTemplate, error) {
	r, err := a.seeder.SeedTemplate(ctx, workspaceID, userID, key)
	if err != nil {
		return user.SeededTemplate{}, err
	}
	return user.SeededTemplate{
		SolutionID:   r.SolutionID,
		CapabilityID: r.CapabilityID,
		DatasetID:    r.DatasetID,
		FeatureSetID: r.FeatureSetID,
	}, nil
}

type onboardingSolutionCreator struct{ svc *ai_solution.Service }

func (a onboardingSolutionCreator) HasSample(ctx context.Context, workspaceID uuid.UUID) (bool, error) {
	return a.svc.HasSample(ctx, workspaceID)
}

func (a onboardingSolutionCreator) CreateSample(ctx context.Context, workspaceID uuid.UUID, name, description, businessDomain string, createdBy uuid.UUID) (uuid.UUID, error) {
	s, err := a.svc.Create(ctx, ai_solution.CreateInput{
		WorkspaceID:    workspaceID,
		Name:           name,
		Description:    description,
		BusinessDomain: businessDomain,
		OwnerID:        onboardingOwner(createdBy),
		IsSample:       true,
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	return s.ID, nil
}

// capBindingLookup / capDeploymentLookup adapt existing services to the
// ai_capability derived-stage signals (P-198) by method shape — ai_capability
// imports neither module.
type capBindingLookup struct{ bindings *capability_binding.Service }

func (l capBindingLookup) HasBoundModel(ctx context.Context, capabilityID uuid.UUID) (bool, error) {
	bs, err := l.bindings.ListHistory(ctx, capabilityID)
	if err != nil {
		return false, err
	}
	return len(bs) > 0, nil
}

type capDeploymentLookup struct{ deps *deployment.Service }

func (l capDeploymentLookup) HasRunningDeployment(ctx context.Context, capabilityID uuid.UUID) (bool, error) {
	_, total, err := l.deps.List(ctx, deployment.ListParams{
		CapabilityID: capabilityID,
		Status:       deployment.StatusRunning,
	})
	if err != nil {
		return false, err
	}
	return total > 0, nil
}

type onboardingCapabilityCreator struct{ svc *ai_capability.Service }

func (a onboardingCapabilityCreator) CreateSample(ctx context.Context, solutionID uuid.UUID, name, description, capType string, inputSchema, outputSchema map[string]any, criteria []onboarding.AcceptanceRule) (uuid.UUID, error) {
	c, err := a.svc.Create(ctx, ai_capability.CreateInput{
		SolutionID:   solutionID,
		Name:         name,
		Description:  description,
		Type:         ai_capability.Type(capType),
		InputSchema:  inputSchema,
		OutputSchema: outputSchema,
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	// Acceptance criteria are set via Update (Create does not accept them).
	ac := ai_capability.AcceptanceCriteria{}
	for _, r := range criteria {
		ac.Rules = append(ac.Rules, ai_capability.AcceptanceRule{
			Metric:    r.Metric,
			Operator:  ai_capability.AcceptanceOperator(r.Operator),
			Threshold: r.Threshold,
		})
	}
	if len(ac.Rules) > 0 {
		if _, err := a.svc.Update(ctx, c.ID, ai_capability.UpdateInput{AcceptanceCriteria: &ac}); err != nil {
			return uuid.UUID{}, err
		}
	}
	return c.ID, nil
}

type onboardingDatasetIngestor struct{ svc *dataset.Service }

func (a onboardingDatasetIngestor) IngestSample(ctx context.Context, workspaceID uuid.UUID, name, description, filename string, content []byte, createdBy uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	d, v, err := a.svc.Ingest(ctx, dataset.IngestInput{
		WorkspaceID: workspaceID,
		Name:        name,
		Description: description,
		CreatedBy:   onboardingOwner(createdBy),
		IsSample:    true,
	}, filename, bytes.NewReader(content))
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, err
	}
	return d.ID, v.ID, nil
}

type onboardingFeatureSetCreator struct{ svc *feature_engineering.Service }

func (a onboardingFeatureSetCreator) CreateAndMaterialize(ctx context.Context, datasetID, datasetVersionID uuid.UUID, name, description string, features []onboarding.FeatureSpec, targetColumn, problemType string, createdBy uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	feats := make([]feature_engineering.Feature, len(features))
	for i, f := range features {
		feats[i] = feature_engineering.Feature{
			Column:    f.Column,
			Name:      f.Name,
			Role:      f.Role,
			Encoding:  feature_engineering.Encoding(f.Encoding),
			Scaling:   feature_engineering.Scaling(f.Scaling),
			Nullable:  f.Nullable,
			FillValue: f.FillValue,
			Transform: f.Transform,
		}
	}
	fs, err := a.svc.Create(ctx, feature_engineering.CreateInput{
		DatasetID:        datasetID,
		DatasetVersionID: datasetVersionID,
		Name:             name,
		Description:      description,
		Features:         feats,
		TargetColumn:     targetColumn,
		ProblemType:      feature_engineering.ProblemType(problemType),
	})
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, err
	}
	v, err := a.svc.CreateVersion(ctx, feature_engineering.CreateVersionInput{
		FeatureSetID: fs.ID,
		CreatedBy:    onboardingOwner(createdBy),
	})
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, err
	}
	return fs.ID, v.ID, nil
}

// platformOverviewCounters adapts the organization, user, and subscription
// services to platformadmin.Counters (P-193), converting the typed status maps
// to the string-keyed shape the console reports. Keeps platformadmin free of
// any module import.
type platformOverviewCounters struct {
	org  *organization.Service
	user *user.Service
	sub  *subscription.Service
}

func (c platformOverviewCounters) OrgCountByStatus(ctx context.Context) (map[string]int, error) {
	m, err := c.org.CountByStatus(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[string(k)] = v
	}
	return out, nil
}

func (c platformOverviewCounters) UserCountByStatus(ctx context.Context) (map[string]int, error) {
	m, err := c.user.CountByStatus(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[string(k)] = v
	}
	return out, nil
}

func (c platformOverviewCounters) SubscriptionCountByPlan(ctx context.Context) ([]platformadmin.PlanCount, error) {
	counts, err := c.sub.CountByPlan(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]platformadmin.PlanCount, 0, len(counts))
	for _, pc := range counts {
		out = append(out, platformadmin.PlanCount{Code: pc.Code, Name: pc.Name, Count: pc.Count})
	}
	return out, nil
}

// driftDeploymentSource adapts the deployment service to the monitoring
// module's DeploymentSource interface (P-082), reducing a Deployment to the
// four ids a drift run needs.
type driftDeploymentSource struct {
	svc *deployment.Service
}

func (d *driftDeploymentSource) Get(ctx context.Context, id uuid.UUID) (monitoring.DeploymentRef, error) {
	dep, err := d.svc.Get(ctx, id)
	if err != nil {
		return monitoring.DeploymentRef{}, err
	}
	return driftRef(dep), nil
}

func (d *driftDeploymentSource) ListRunning(ctx context.Context) ([]monitoring.DeploymentRef, error) {
	deps, err := d.svc.ListRunning(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]monitoring.DeploymentRef, 0, len(deps))
	for _, dep := range deps {
		out = append(out, driftRef(dep))
	}
	return out, nil
}

// connectorWorkspaceOrgLookup adapts the workspace service to the connector
// module's WorkspaceOrgLookup interface (P-148): connectors are
// workspace-scoped but the central secret store is org-scoped, so a
// secret_id reference check needs to resolve the workspace's owning org.
type connectorWorkspaceOrgLookup struct {
	ws *workspace.Service
}

func (l *connectorWorkspaceOrgLookup) OrgOf(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error) {
	w, err := l.ws.Get(ctx, workspaceID)
	if err != nil {
		return uuid.UUID{}, err
	}
	return w.OrganizationID, nil
}

func driftRef(d *deployment.Deployment) monitoring.DeploymentRef {
	return monitoring.DeploymentRef{
		ID:           d.ID,
		WorkspaceID:  d.WorkspaceID,
		CapabilityID: d.CapabilityID,
		ModelID:      d.ModelVersionID,
	}
}

// driftBaselineSource adapts the model registry and feature engineering
// services to the monitoring module's BaselineSource interface: it walks
// model → feature set version → dataset version to find the raw training CSV a
// baseline is binned from.
//
// The raw dataset version is the right source, not the materialized feature set
// CSV: the latter holds label-encoded, scaled values, whereas live prediction
// inputs arrive as raw contract values. Binning the two together would report
// encoding as drift.
type driftBaselineSource struct {
	models   *model_registry.Service
	fe       *feature_engineering.Service
	datasets *dataset.Service
}

func (b *driftBaselineSource) ResolveBaselineSource(ctx context.Context, modelID uuid.UUID) (monitoring.BaselineSourceRef, error) {
	m, err := b.models.Get(ctx, modelID)
	if err != nil {
		return monitoring.BaselineSourceRef{}, err
	}
	fsv, err := b.fe.GetVersion(ctx, m.FeatureSetVersionID)
	if err != nil {
		return monitoring.BaselineSourceRef{}, err
	}
	dv, err := b.datasets.GetVersion(ctx, fsv.DatasetVersionID)
	if err != nil {
		return monitoring.BaselineSourceRef{}, err
	}
	ref := monitoring.BaselineSourceRef{
		DatasetVersionID: fsv.DatasetVersionID,
		SourceKey:        dv.StorageKey,
	}
	if tc, ok := fsv.ConfigSnapshot["target_column"].(string); ok {
		ref.TargetColumn = tc
	}
	return ref, nil
}

// driftCapabilitySource adapts the ai_capability service to the monitoring
// module's CapabilityContractSource interface, exposing the contract's input
// field names and its primary output field name.
type driftCapabilitySource struct {
	caps *ai_capability.Service
}

func (c *driftCapabilitySource) InputColumns(ctx context.Context, capabilityID uuid.UUID) ([]string, error) {
	cap, err := c.caps.Get(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	fields := ai_capability.InputFields(cap.InputSchema)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, f.Name)
	}
	return out, nil
}

func (c *driftCapabilitySource) PrimaryOutputField(ctx context.Context, capabilityID uuid.UUID) (string, error) {
	cap, err := c.caps.Get(ctx, capabilityID)
	if err != nil {
		return "", err
	}
	return ai_capability.PrimaryOutputField(cap.OutputSchema), nil
}

// driftSampleSource adapts the prediction history service to the monitoring
// module's DriftSampleSource interface.
type driftSampleSource struct {
	history *prediction.HistoryService
}

func (s *driftSampleSource) ListDriftSamples(ctx context.Context, deploymentID uuid.UUID, from, to time.Time, limit int) ([]monitoring.DriftSample, error) {
	events, err := s.history.ListSucceededInWindow(ctx, deploymentID, from, to, limit)
	if err != nil {
		return nil, err
	}
	out := make([]monitoring.DriftSample, 0, len(events))
	for _, e := range events {
		out = append(out, monitoring.DriftSample{Inputs: e.Inputs, Outputs: e.Outputs})
	}
	return out, nil
}

// driftMetricsRecorder adapts the observability drift gauges to the monitoring
// module's DriftMetricsRecorder interface, so the module publishes scores
// without importing Prometheus.
type driftMetricsRecorder struct {
	m *observability.DriftMetrics
}

func (r *driftMetricsRecorder) ObserveDriftRun(deploymentID, capabilityID string, run *monitoring.DriftRun) {
	r.m.ObserveRun(deploymentID, capabilityID, string(run.Status), run.DatasetDriftScore, run.PredictionDriftScore)
	// Republish the whole feature set each run: a feature dropped from the
	// contract must stop reporting its last score rather than pinning a stale
	// alert forever.
	r.m.ResetFeatures(deploymentID)
	for _, f := range run.Features {
		r.m.ObserveFeature(deploymentID, capabilityID, f.Name, f.PSI)
	}
}

// workspaceOrgResolver adapts the workspace service to the ai_solution module's
// OrgResolver (P-190): the solution quota is org-scoped but a solution create
// only carries a workspace id, so resolve the workspace's owning org.
type workspaceOrgResolver struct{ ws *workspace.Service }

func (r workspaceOrgResolver) OrgOfWorkspace(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error) {
	w, err := r.ws.Get(ctx, workspaceID)
	if err != nil {
		return uuid.UUID{}, err
	}
	return w.OrganizationID, nil
}

// solutionOrgResolver adapts the solution + workspace services to the
// ai_capability module's OrgResolver (P-190): resolve a solution's owning org
// (solution → workspace → org) so the per-solution capability quota can find
// the plan to enforce.
type solutionOrgResolver struct {
	sol *ai_solution.Service
	ws  *workspace.Service
}

func (r solutionOrgResolver) OrgOfSolution(ctx context.Context, solutionID uuid.UUID) (uuid.UUID, error) {
	s, err := r.sol.Get(ctx, solutionID)
	if err != nil {
		return uuid.UUID{}, err
	}
	w, err := r.ws.Get(ctx, s.WorkspaceID)
	if err != nil {
		return uuid.UUID{}, err
	}
	return w.OrganizationID, nil
}

// solutionResolver adapts the AI Solution service to the AI Studio create path
// (P-147): resolve/lazy-provision the workspace's system solution, and validate
// an advanced solution override belongs to the workspace.
type solutionResolver struct{ svc *ai_solution.Service }

func (r solutionResolver) EnsureDefaultGenerative(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error) {
	sol, err := r.svc.EnsureDefaultGenerative(ctx, workspaceID)
	if err != nil {
		return uuid.UUID{}, err
	}
	return sol.ID, nil
}

func (r solutionResolver) SolutionInWorkspace(ctx context.Context, solutionID, workspaceID uuid.UUID) (bool, error) {
	return r.svc.SolutionInWorkspace(ctx, solutionID, workspaceID)
}

// genPinSource adapts the model adapter service to the generative module's
// PinSource: activating a prompt version is refused unless a model is pinned to
// the capability, so a prompt with no model behind it can never deploy.
// finetuneBudgetGuard adapts the budget service to the fine-tune module's
// CostGuard: a fine-tune draws down the same per-org budget generative inference
// does (P-144/P-145), so the org's monthly cap covers both.
type finetuneBudgetGuard struct{ budget *budget.Service }

func (g *finetuneBudgetGuard) Check(ctx context.Context, orgID uuid.UUID) error {
	return g.budget.CheckOrgSpend(ctx, orgID)
}

func (g *finetuneBudgetGuard) Record(ctx context.Context, orgID uuid.UUID, costUSD float64) {
	g.budget.RecordOrgCost(ctx, orgID, costUSD)
}

type genPinSource struct{ ma *modeladapter.Service }

func (g genPinSource) HasPin(ctx context.Context, capabilityID uuid.UUID, version int) (bool, error) {
	_, err := g.ma.GetPin(ctx, capabilityID, version)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// judgeResolver adapts the model adapter service to the generative evaluation
// module's JudgeResolver: it resolves a stored adapter into a runtime Adapter
// plus its exact model identifier for the LLM-as-judge scorer (P-142).
type judgeResolver struct{ ma *modeladapter.Service }

func (j judgeResolver) Resolve(ctx context.Context, adapterID uuid.UUID) (modeladapter.Adapter, string, error) {
	adapter, ma, err := j.ma.Resolve(ctx, adapterID)
	if err != nil {
		return nil, "", err
	}
	return adapter, ma.ModelIdentifier, nil
}

// connectorDatasetSink adapts the dataset service to the connector module's
// DatasetSink interface: a connector sync pulls a CSV and hands it here, and
// dataset.Ingest stages, validates, and freezes it into a version — the same
// gate an interactive upload passes, so a connector-produced version is
// governed identically.
type connectorDatasetSink struct {
	ds *dataset.Service
}

func (s *connectorDatasetSink) Ingest(ctx context.Context, in connector.DatasetIngest, r io.Reader) (connector.DatasetVersionRef, error) {
	d, v, err := s.ds.Ingest(ctx, dataset.IngestInput{
		WorkspaceID: in.WorkspaceID,
		DatasetID:   in.DatasetID,
		Name:        in.Name,
		Description: in.Description,
		CreatedBy:   in.CreatedBy,
	}, "connector.csv", r)
	if err != nil {
		return connector.DatasetVersionRef{}, err
	}
	return connector.DatasetVersionRef{
		DatasetID:     d.ID,
		VersionID:     v.ID,
		VersionNumber: v.VersionNumber,
		RowCount:      v.RowCount,
	}, nil
}

// storageArtifactChecker adapts *storage.Client to the deployment module's
// ArtifactChecker interface, reporting whether a model artifact exists before
// the provisioner brings a runtime up.
type storageArtifactChecker struct {
	c *storage.Client
}

func (a storageArtifactChecker) Exists(ctx context.Context, key string) (bool, error) {
	_, ok, err := a.c.Head(ctx, key)
	return ok, err
}

// workflowPredictor adapts the prediction service to the workflow module's
// Predictor: a capability step scores through the same contract-validated path
// the real-time endpoint uses. A MODEL_UNAVAILABLE (no runtime / no live route)
// is reported retryable so the executor's per-step policy can retry it.
type workflowPredictor struct {
	pred *prediction.Service
}

func (p *workflowPredictor) Predict(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any) (map[string]any, bool, error) {
	resp, err := p.pred.Predict(ctx, capabilityID, inputs, nil)
	if err != nil {
		return nil, workflowRetryable(err), err
	}
	return resp.Outputs, false, nil
}

// workflowRetryable reports whether a prediction failure is worth retrying: a
// missing runtime or a transient 503 is, a contract-validation failure is not.
func workflowRetryable(err error) bool {
	if errors.Is(err, prediction.ErrPredictorUnavailable) {
		return true
	}
	if de := domerr.As(err); de != nil {
		return de.Code == domerr.CodeInternal
	}
	return false
}

// workflowDeploymentResolver adapts the prediction route registry to the
// workflow module's DeploymentResolver: a capability's active deployment is the
// live route the real-time endpoint would dispatch against, so a workflow scores
// exactly what a direct call would.
type workflowDeploymentResolver struct {
	pred *prediction.Service
}

func (d *workflowDeploymentResolver) ActiveDeployment(ctx context.Context, capabilityID uuid.UUID) (workflow.DeploymentRef, bool, error) {
	for _, route := range d.pred.Routes() {
		if route.CapabilityID == capabilityID {
			return workflow.DeploymentRef{DeploymentID: route.DeploymentID, ArtifactRef: route.ArtifactRef}, true, nil
		}
	}
	return workflow.DeploymentRef{}, false, nil
}

// workflowConnectorSource adapts the connector service to the workflow module's
// ConnectorSource for save-time validation that an external-action step names a
// real connector in the workflow's workspace. The credential never leaves the
// connector module (P-085).
type workflowConnectorSource struct {
	conns *connector.Service
}

func (c *workflowConnectorSource) Exists(ctx context.Context, connectorID, workspaceID uuid.UUID) (bool, error) {
	conn, err := c.conns.Get(ctx, connectorID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return false, nil
		}
		return false, err
	}
	return conn.WorkspaceID == workspaceID, nil
}

// workflowLogExternalExecutor is the placeholder external-action executor: it
// logs the action and reports success without performing a side effect. A real
// outbound connector type (P-085 connectors are inbound today) is post-MVP; the
// idempotency key is logged so the wiring is provably in place for one.
type workflowLogExternalExecutor struct {
	log *slog.Logger
}

func (e workflowLogExternalExecutor) Execute(ctx context.Context, connectorID uuid.UUID, inputs map[string]any, idempotencyKey string) (map[string]any, bool, error) {
	e.log.Info("workflow: external action (logged, not dispatched)",
		"connector_id", connectorID, "idempotency_key", idempotencyKey)
	return map[string]any{"status": "logged", "idempotency_key": idempotencyKey}, false, nil
}

// workflowLogNotifier logs a run's terminal outcome. A real channel is post-MVP,
// the same staging as the retraining notifier.
type workflowLogNotifier struct {
	log *slog.Logger
}

func (n workflowLogNotifier) WorkflowRunFinished(ctx context.Context, run *workflow.Run) {
	n.log.Info("workflow: run finished",
		"run_id", run.ID, "workflow_id", run.WorkflowID, "status", run.Status, "trigger", run.Trigger)
}

// capabilityScopeResolver walks capability → solution → workspace → org. It
// serves both the agenttool module's OrgResolver (grant/tool tenancy) and the
// agent module's ScopeResolver (stamping a run with its tenant scope).
type capabilityScopeResolver struct {
	caps *ai_capability.Service
	sols *ai_solution.Service
	ws   *workspace.Service
}

func (r *capabilityScopeResolver) ScopeOfCapability(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	cap, err := r.caps.Get(ctx, capabilityID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, err
	}
	sol, err := r.sols.Get(ctx, cap.SolutionID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, err
	}
	w, err := r.ws.Get(ctx, sol.WorkspaceID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, err
	}
	return w.OrganizationID, w.ID, nil
}

func (r *capabilityScopeResolver) OrgOfCapability(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error) {
	orgID, _, err := r.ScopeOfCapability(ctx, capabilityID)
	return orgID, err
}

// agentToolPredictor adapts the prediction service to the agent tool
// registry's Predictor: a "predict" tool scores through the SAME
// contract-validated path the real-time endpoint uses, so a tool call is
// validated, recorded to history, and metered exactly like a direct one.
type agentToolPredictor struct {
	pred *prediction.Service
}

func (p *agentToolPredictor) Predict(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any) (map[string]any, error) {
	resp, err := p.pred.Predict(ctx, capabilityID, inputs, nil)
	if err != nil {
		return nil, err
	}
	return resp.Outputs, nil
}

// agentDatasetStats adapts the dataset service to the registry's
// DatasetStatsSource: read-only statistics, workspace-scoped — a dataset in
// another workspace answers not-found, never the other tenant's numbers.
// knowledgeStore adapts the S3 client to knowledge.ObjectStore (P-203). Only
// primitives cross the seam, so the knowledge module never imports the storage
// package's types.
type knowledgeStore struct {
	c *storage.Client
}

func (k knowledgeStore) Put(ctx context.Context, key, contentType string, body []byte) error {
	return k.c.Put(ctx, key, contentType, bytes.NewReader(body))
}

func (k knowledgeStore) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return k.c.PresignGet(ctx, key, ttl)
}

type agentDatasetStats struct {
	ds *dataset.Service
}

func (a *agentDatasetStats) Stats(ctx context.Context, workspaceID, datasetID uuid.UUID) (map[string]any, error) {
	d, err := a.ds.GetStats(ctx, datasetID)
	if err != nil {
		return nil, err
	}
	if d.WorkspaceID != workspaceID {
		return nil, domerr.New(domerr.CodeNotFound, "dataset not found")
	}
	columns := make([]any, 0, len(d.SchemaSnapshot))
	for _, c := range d.SchemaSnapshot {
		columns = append(columns, map[string]any{"name": c.Name, "type": c.Type})
	}
	return map[string]any{
		"dataset_id": d.ID.String(),
		"name":       d.Name,
		"status":     string(d.Status),
		"version":    d.Version,
		"row_count":  d.RowCount,
		"size_bytes": d.SizeBytes,
		"columns":    columns,
		"statistics": d.Statistics,
	}, nil
}

// agentConnectorSyncer adapts the connector service to the registry's
// ConnectorSyncer: a connector-backed tool triggers the existing inbound sync
// (P-085). Credentials stay inside the connector module; the tool output
// carries only sync/dataset references.
type agentConnectorSyncer struct {
	conns *connector.Service
}

func (a *agentConnectorSyncer) Sync(ctx context.Context, connectorID, workspaceID uuid.UUID) (map[string]any, error) {
	c, err := a.conns.Get(ctx, connectorID)
	if err != nil {
		return nil, err
	}
	if c.WorkspaceID != workspaceID {
		return nil, domerr.New(domerr.CodeNotFound, "connector not found")
	}
	sync, err := a.conns.Sync(ctx, connectorID, connector.SyncTriggerManual, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"sync_id":      sync.ID.String(),
		"connector_id": sync.ConnectorID.String(),
		"status":       string(sync.Status),
	}
	if sync.DatasetID != nil {
		out["dataset_id"] = sync.DatasetID.String()
	}
	return out, nil
}

// agentBudgetGuard adapts the budget service to the agent module's CostGuard:
// agent model calls draw down the same P-145 monthly capability/org budgets
// generative inference does.
type agentBudgetGuard struct {
	budget *budget.Service
}

func (g *agentBudgetGuard) Check(ctx context.Context, capabilityID uuid.UUID) error {
	return g.budget.Check(ctx, capabilityID)
}

func (g *agentBudgetGuard) Record(capabilityID uuid.UUID, inputTokens, outputTokens int, costUSD float64) {
	g.budget.Record(capabilityID, prediction.TokenUsage{InputTokens: inputTokens, OutputTokens: outputTokens}, costUSD)
}

// otelSpanTracer adapts the observability span helper to the agent module's
// Tracer so per-step spans ride the existing OTel pipeline.
type otelSpanTracer struct{}

func (otelSpanTracer) StartSpan(ctx context.Context, name string, attrs map[string]string) (context.Context, func()) {
	return observability.StartSpan(ctx, name, attrs)
}

// agentLogNotifier logs a run's terminal outcome — same staging as the
// retraining/workflow notifiers.
type agentLogNotifier struct {
	log *slog.Logger
}

func (n agentLogNotifier) AgentRunFinished(ctx context.Context, run *agent.Run) {
	n.log.Info("agent: run finished",
		"run_id", run.ID, "capability_id", run.CapabilityID, "status", run.Status,
		"turns", run.Turns, "cost_usd", run.CostUSD, "violations", run.Violations)
}

// ── P-204 session seams ──────────────────────────────────────────────────────
//
// The session service and its two consumers know each other only by method
// shape. SessionContext/SessionPrincipal already match both consumers' ports
// verbatim; only RecordTurn differs (an agent turn carries a tool digest and a
// run id, a generative turn does not), so these two adapters bridge it — the
// agentBudgetGuard pattern.

// sessionConversationStore adapts the session service to the prediction module's
// ConversationStore: the generative serving path.
type sessionConversationStore struct {
	sess *session.Service
}

func (c *sessionConversationStore) SessionContext(ctx context.Context, sessionID, capabilityID uuid.UUID) (string, error) {
	return c.sess.SessionContext(ctx, sessionID, capabilityID)
}

func (c *sessionConversationStore) RecordTurn(ctx context.Context, sessionID uuid.UUID,
	userContent, assistantContent string, inputTokens, outputTokens int, costUSD float64) error {
	return c.sess.RecordTurn(ctx, session.TurnInput{
		SessionID:        sessionID,
		UserContent:      userContent,
		AssistantContent: assistantContent,
		InputTokens:      inputTokens,
		OutputTokens:     outputTokens,
		CostUSD:          costUSD,
	})
}

// agentConversation adapts the session service to the agent module's
// Conversation: the loop reads the transcript, inherits the session's immutable
// principal, and writes back a digest of what its tools returned.
type agentConversation struct {
	sess *session.Service
}

func (c *agentConversation) SessionContext(ctx context.Context, sessionID, capabilityID uuid.UUID) (string, error) {
	return c.sess.SessionContext(ctx, sessionID, capabilityID)
}

func (c *agentConversation) SessionPrincipal(ctx context.Context, sessionID, capabilityID uuid.UUID) (map[string]any, error) {
	return c.sess.SessionPrincipal(ctx, sessionID, capabilityID)
}

func (c *agentConversation) RecordTurn(ctx context.Context, sessionID uuid.UUID,
	userContent, assistantContent string, toolNames []string, toolOutputs []map[string]any,
	inputTokens, outputTokens int, costUSD float64, runID uuid.UUID) error {
	// The two slices are parallel and in call order; zip defensively rather than
	// trusting the lengths, because a mismatch would attribute one tool's data to
	// another tool's name in the replayed digest.
	n := len(toolNames)
	if len(toolOutputs) < n {
		n = len(toolOutputs)
	}
	results := make([]session.ToolResult, 0, n)
	for i := 0; i < n; i++ {
		results = append(results, session.ToolResult{Tool: toolNames[i], Output: toolOutputs[i]})
	}
	var runRef *uuid.UUID
	if runID != (uuid.UUID{}) {
		runRef = &runID
	}
	return c.sess.RecordTurn(ctx, session.TurnInput{
		SessionID:        sessionID,
		UserContent:      userContent,
		AssistantContent: assistantContent,
		ToolDigest:       session.BuildDigest(results),
		InputTokens:      inputTokens,
		OutputTokens:     outputTokens,
		CostUSD:          costUSD,
		RunID:            runRef,
	})
}

// sessionResponder routes POST /sessions/{id}/messages to whichever serving path
// the capability actually has. It exists so a chat client has one endpoint, while
// the turn is still recorded by the serving path itself — recording it here too
// would double every message in the transcript.
type sessionResponder struct {
	caps  *ai_capability.Service
	pred  *prediction.Service
	agent *agent.Service
}

func (s *sessionResponder) RespondInSession(ctx context.Context, sessionID, capabilityID uuid.UUID,
	inputs map[string]any, userID *uuid.UUID) (map[string]any, bool, error) {
	cap, err := s.caps.Get(ctx, capabilityID)
	if err != nil {
		return nil, false, err
	}
	if cap.Type.IsAgent() {
		// An agent turn IS a run: 202 + poll, the same asynchrony the
		// session-less agent endpoint has. principal is deliberately not passed —
		// a session-bound run inherits the session's.
		run, rerr := s.agent.Trigger(ctx, agent.TriggerInput{
			CapabilityID: capabilityID,
			Goal:         inputs,
			SessionID:    &sessionID,
			CreatedBy:    userID,
		})
		if rerr != nil {
			return nil, false, rerr
		}
		return map[string]any{
			"run_id":     run.ID.String(),
			"status":     string(run.Status),
			"status_url": "/api/v1/agent-runs/" + run.ID.String(),
		}, true, nil
	}
	resp, perr := s.pred.PredictInSession(ctx, capabilityID, inputs, userID, &sessionID)
	if perr != nil {
		return nil, false, perr
	}
	return resp.Outputs, false, nil
}

// createAdmin provisions (or repairs) a platform_admin super-admin directly
// against the database, bypassing the self-serve registration flow and its
// email-verification gate. It is idempotent: re-running with the same email
// resets the password, re-verifies the account, and re-asserts the
// platform_admin role. Password comes from --password or AIFORGE_ADMIN_PASSWORD
// (the env var keeps the secret out of shell history / process listings).
//
// The same binary/image runs this in both dev (`go run ./cmd/aiforge
// create-admin ...`) and prod (`docker compose -f docker-compose.vps.yml run
// --rm aiforge create-admin ...`), so the two environments provision the
// super-admin identically.
func createAdmin(args []string) error {
	fs := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	email := fs.String("email", "", "admin email (required)")
	password := fs.String("password", "", "admin password (or set AIFORGE_ADMIN_PASSWORD)")
	name := fs.String("name", "", "display name (defaults to the email local part)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	addr := strings.TrimSpace(strings.ToLower(*email))
	if addr == "" {
		return errors.New("create-admin: --email is required")
	}
	pw := *password
	if pw == "" {
		pw = os.Getenv("AIFORGE_ADMIN_PASSWORD")
	}
	if len(pw) < 8 {
		return errors.New("create-admin: password must be at least 8 characters (pass --password or set AIFORGE_ADMIN_PASSWORD)")
	}
	display := strings.TrimSpace(*name)
	if display == "" {
		display = addr
		if i := strings.IndexByte(addr, '@'); i > 0 {
			display = addr[:i]
		}
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if cfg.DatabaseDSN == "" {
		return errors.New("create-admin: AIFORGE_DB_DSN is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := db.New(ctx, cfg.DatabaseDSN)
	if err != nil {
		return fmt.Errorf("connect db: %w", err)
	}
	defer pool.Close()

	hash, err := auth.HashPassword(pw)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	userRepo := user.NewRepository(pool)
	rbacSvc := rbac.NewService(rbac.NewRepository(pool))

	existing, err := userRepo.GetByEmail(ctx, addr)
	switch {
	case err == nil:
		// User exists — reset password, reactivate, promote to admin type.
		if _, err := pool.Exec(ctx,
			`UPDATE users SET password_hash = $1, status = 'active', type = 'admin', updated_at = now()
			 WHERE id = $2 AND deleted_at IS NULL`, hash, existing.ID); err != nil {
			return fmt.Errorf("update user: %w", err)
		}
		if err := userRepo.MarkEmailVerified(ctx, existing.ID); err != nil {
			return fmt.Errorf("verify email: %w", err)
		}
		if err := rbacSvc.AssignPlatformAdmin(ctx, existing.ID); err != nil {
			return fmt.Errorf("assign platform_admin: %w", err)
		}
		fmt.Printf("updated existing user %s (%s) as platform_admin\n", addr, existing.ID)
	case domerr.As(err) != nil && domerr.As(err).Code == domerr.CodeNotFound:
		u, err := userRepo.Create(ctx, user.CreateUserInput{
			Email:        addr,
			DisplayName:  display,
			PasswordHash: hash,
			Type:         user.TypeAdmin,
		})
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}
		if err := userRepo.MarkEmailVerified(ctx, u.ID); err != nil {
			return fmt.Errorf("verify email: %w", err)
		}
		if err := rbacSvc.AssignPlatformAdmin(ctx, u.ID); err != nil {
			return fmt.Errorf("assign platform_admin: %w", err)
		}
		fmt.Printf("created user %s (%s) as platform_admin\n", addr, u.ID)
	default:
		return fmt.Errorf("look up user: %w", err)
	}
	return nil
}

func printUsage(w io.Writer) {
	const usage = `aiforge — AI Solution Lifecycle Platform

Usage:
  aiforge serve         start the HTTP control plane
  aiforge create-admin  provision a platform_admin (--email, --password|AIFORGE_ADMIN_PASSWORD)
  aiforge healthcheck   probe the local /healthz (container healthcheck)
  aiforge help          show this help
`
	_, _ = io.WriteString(w, usage)
}
