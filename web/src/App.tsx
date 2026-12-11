import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Route, Routes } from 'react-router-dom'
import { AppLayout } from './components/layout/AppLayout'
import { RequireAuth } from './components/RequireAuth'
import { Toaster } from './components/ui/Toaster'
import { LoginPage } from './pages/auth/LoginPage'
import { RegisterPage } from './pages/auth/RegisterPage'
import { ForgotPasswordPage } from './pages/auth/ForgotPasswordPage'
import { ResetPasswordPage } from './pages/auth/ResetPasswordPage'
import { VerifyEmailPage } from './pages/auth/VerifyEmailPage'
import { GoogleCallbackPage } from './pages/auth/GoogleCallbackPage'
import { DashboardPage } from './pages/DashboardPage'
import { LandingPage } from './pages/LandingPage'
import { TermsPage } from './pages/legal/TermsPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { ProfilePage } from './pages/ProfilePage'
import { TokensPage } from './pages/TokensPage'
import { OrganizationsPage } from './pages/admin/OrganizationsPage'
import { UsersPage } from './pages/admin/UsersPage'
import { OrganizationDetailPage } from './pages/admin/OrganizationDetailPage'
import { WorkspaceDetailPage } from './pages/admin/WorkspaceDetailPage'
import { DatasetsPage } from './pages/datasets/DatasetsPage'
import { DatasetDetailPage } from './pages/datasets/DatasetDetailPage'
import { FeatureSetDetailPage } from './pages/datasets/FeatureSetDetailPage'
import { TrainingPage } from './pages/training/TrainingPage'
import { ExperimentDetailPage } from './pages/training/ExperimentDetailPage'
import { ExperimentComparePage } from './pages/training/ExperimentComparePage'
import { SolutionsPage } from './pages/solutions/SolutionsPage'
import { SolutionDetailPage } from './pages/solutions/SolutionDetailPage'
import { CapabilityDetailPage } from './pages/solutions/CapabilityDetailPage'
import { ModelsPage } from './pages/models/ModelsPage'
import { ModelDetailPage } from './pages/models/ModelDetailPage'
import { DeploymentsPage } from './pages/deployments/DeploymentsPage'
import { DeploymentDetailPage } from './pages/deployments/DeploymentDetailPage'
import { BatchPredictionsPage } from './pages/batch/BatchPredictionsPage'
import { BatchPredictionDetailPage } from './pages/batch/BatchPredictionDetailPage'
import { KnowledgeSourcesPage } from './pages/knowledge/KnowledgeSourcesPage'
import { FineTuningPage } from './pages/finetune/FineTuningPage'
import { SecretsPage } from './pages/secrets/SecretsPage'
import { PluginsPage } from './pages/plugins/PluginsPage'
import { PluginDetailPage } from './pages/plugins/PluginDetailPage'
import { ConnectorsPage } from './pages/connectors/ConnectorsPage'
import { ConnectorDetailPage } from './pages/connectors/ConnectorDetailPage'
import { MonitoringPage } from './pages/monitoring/MonitoringPage'
import { BudgetsPage } from './pages/budgets/BudgetsPage'
import { PlansPage } from './pages/subscription/PlansPage'
import { RequirePermission } from './features/rbac/RequirePermission'
import { AiStudioPage } from './pages/ai-studio/AiStudioPage'
import { GenerativeCapabilityDetailPage } from './pages/ai-studio/GenerativeCapabilityDetailPage'
import { WorkflowsPage } from './pages/workflows/WorkflowsPage'
import { WorkflowDetailPage } from './pages/workflows/WorkflowDetailPage'
import { WorkflowEditorPage } from './pages/workflows/WorkflowEditorPage'
import { WorkflowRunDetailPage } from './pages/workflows/WorkflowRunDetailPage'
import { AgentToolsPage } from './pages/agent-tools/AgentToolsPage'
import { ToolWorkersPage } from './pages/tool-workers/ToolWorkersPage'
import { ChatPage } from './pages/chat/ChatPage'
import { AgentRunDetailPage } from './pages/agent/AgentRunDetailPage'
import { AgentApprovalsPage } from './pages/agent/AgentApprovalsPage'
import { lazy, Suspense } from 'react'
import { DocsLayout } from './pages/docs/DocsLayout'
import { Navigate } from 'react-router-dom'
import { HOME_SLUG } from './features/docs/manifest'
import { useAuthStore } from './stores/auth'

// Docs pages pull in react-markdown + highlight.js (and, on demand, rapidoc /
// mermaid). Lazy-load them so that weight lands only when a reader opens /docs,
// not in the app's initial bundle.
const DocPage = lazy(() => import('./pages/docs/DocPage').then((m) => ({ default: m.DocPage })))
const ApiReferencePage = lazy(() =>
  import('./pages/docs/ApiReferencePage').then((m) => ({ default: m.ApiReferencePage })),
)
const GettingStartedPage = lazy(() =>
  import('./pages/docs/GettingStartedPage').then((m) => ({ default: m.GettingStartedPage })),
)

const docsFallback = <p className="text-muted-foreground text-sm">Loading…</p>

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, refetchOnWindowFocus: false },
  },
})

// Root gate: pradra.com shows the marketing landing page to visitors and
// sends signed-in users straight to their dashboard.
function HomeRoute() {
  const authed = useAuthStore((s) => s.accessToken !== null)
  return authed ? <Navigate to="/dashboard" replace /> : <LandingPage />
}

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <Routes>
          {/* Public marketing landing page at the root — standalone, no auth.
              Signed-in users are bounced to /dashboard by HomeRoute. */}
          <Route path="/" element={<HomeRoute />} />
          {/* Old landing URL — keep inbound links alive. */}
          <Route path="/welcome" element={<Navigate to="/" replace />} />
          <Route path="/login" element={<LoginPage />} />
          <Route path="/register" element={<RegisterPage />} />
          <Route path="/forgot-password" element={<ForgotPasswordPage />} />
          <Route path="/reset-password" element={<ResetPasswordPage />} />
          <Route path="/verify-email" element={<VerifyEmailPage />} />
          <Route path="/auth/google/callback" element={<GoogleCallbackPage />} />
          {/* Public legal page — readable without signing in. */}
          <Route path="/terms" element={<TermsPage />} />
          {/* Public documentation portal — readable without signing in. It has
              its own standalone shell (DocsLayout), not the authenticated
              AppLayout, so it must live OUTSIDE RequireAuth. */}
          <Route path="docs" element={<DocsLayout />}>
            <Route index element={<Navigate to={`/docs/${HOME_SLUG}`} replace />} />
            <Route
              path="sdk"
              element={<Suspense fallback={docsFallback}>{<GettingStartedPage />}</Suspense>}
            />
            {/* Old URL for the SDK material — keep inbound links alive. */}
            <Route path="getting-started" element={<Navigate to="/docs/sdk" replace />} />
            <Route
              path="api"
              element={<Suspense fallback={docsFallback}>{<ApiReferencePage />}</Suspense>}
            />
            <Route
              path=":slug"
              element={<Suspense fallback={docsFallback}>{<DocPage />}</Suspense>}
            />
          </Route>
          <Route element={<RequireAuth />}>
            <Route element={<AppLayout />}>
              <Route path="dashboard" element={<DashboardPage />} />
              <Route path="profile" element={<ProfilePage />} />
              <Route path="tokens" element={<TokensPage />} />
              <Route path="ai-studio" element={<AiStudioPage />} />
              <Route path="chat" element={<ChatPage />} />
              <Route path="chat/:sessionId" element={<ChatPage />} />
              <Route
                path="ai-studio/capabilities/:capabilityId"
                element={<GenerativeCapabilityDetailPage />}
              />
              <Route path="knowledge" element={<KnowledgeSourcesPage />} />
              <Route path="finetune" element={<FineTuningPage />} />
              <Route path="solutions" element={<SolutionsPage />} />
              <Route path="solutions/:solutionId" element={<SolutionDetailPage />} />
              <Route
                path="solutions/:solutionId/capabilities/:capabilityId"
                element={<CapabilityDetailPage />}
              />
              <Route path="connectors" element={<ConnectorsPage />} />
              <Route path="connectors/:connectorId" element={<ConnectorDetailPage />} />
              <Route path="datasets" element={<DatasetsPage />} />
              <Route path="datasets/:datasetId" element={<DatasetDetailPage />} />
              <Route
                path="datasets/:datasetId/feature-sets/:featureSetId"
                element={<FeatureSetDetailPage />}
              />
              <Route path="training" element={<TrainingPage />} />
              <Route path="training/experiments/:experimentId" element={<ExperimentDetailPage />} />
              <Route path="training/compare" element={<ExperimentComparePage />} />
              <Route path="models" element={<ModelsPage />} />
              <Route path="models/:modelId" element={<ModelDetailPage />} />
              <Route path="deployments" element={<DeploymentsPage />} />
              <Route path="deployments/:deploymentId" element={<DeploymentDetailPage />} />
              <Route path="batch-predictions" element={<BatchPredictionsPage />} />
              <Route path="batch-predictions/:jobId" element={<BatchPredictionDetailPage />} />
              <Route path="monitoring" element={<MonitoringPage />} />
              <Route path="budgets" element={<BudgetsPage />} />
              <Route path="workflows" element={<WorkflowsPage />} />
              <Route path="workflows/new" element={<WorkflowEditorPage />} />
              <Route path="workflows/:workflowId" element={<WorkflowDetailPage />} />
              <Route path="workflows/:workflowId/edit" element={<WorkflowEditorPage />} />
              <Route path="workflow-runs/:runId" element={<WorkflowRunDetailPage />} />
              <Route path="agent-tools" element={<AgentToolsPage />} />
              <Route
                path="tool-workers"
                element={
                  <RequirePermission action="manage" resource="tool_worker" scope="org">
                    <ToolWorkersPage />
                  </RequirePermission>
                }
              />
              <Route path="agent-runs/:runId" element={<AgentRunDetailPage />} />
              <Route path="agent-approvals" element={<AgentApprovalsPage />} />
              <Route
                path="secrets"
                element={
                  <RequirePermission action="manage" resource="secrets" scope="org">
                    <SecretsPage />
                  </RequirePermission>
                }
              />
              <Route
                path="plugins"
                element={
                  <RequirePermission action="manage" resource="plugin" scope="org">
                    <PluginsPage />
                  </RequirePermission>
                }
              />
              <Route path="plugins/:pluginId" element={<PluginDetailPage />} />
              <Route
                path="plans"
                element={
                  <RequirePermission action="manage" resource="subscription_plan">
                    <PlansPage />
                  </RequirePermission>
                }
              />
              <Route path="administration" element={<OrganizationsPage />} />
              <Route
                path="administration/users"
                element={
                  <RequirePermission action="read" resource="user">
                    <UsersPage />
                  </RequirePermission>
                }
              />
              <Route
                path="administration/organizations/:orgId"
                element={<OrganizationDetailPage />}
              />
              <Route path="administration/workspaces/:wsId" element={<WorkspaceDetailPage />} />
              <Route path="*" element={<NotFoundPage />} />
            </Route>
          </Route>
        </Routes>
      </BrowserRouter>
      <Toaster />
    </QueryClientProvider>
  )
}
