import { Tabs, TabsContent, TabsList, TabsTrigger } from '../../../components/ui/tabs'
import { ModelPinTab } from '../generative/ModelPinTab'
import { ConfigTab } from './ConfigTab'
import { EvalTab } from './EvalTab'
import { HealthCard } from './HealthCard'
import { RunsTab } from './RunsTab'
import { ToolsTab } from './ToolsTab'

// AgentSection is the authoring surface for an `agent` capability (P-160/
// P-161/P-162): pick the pinned model, set guardrails, grant tools, trigger
// and inspect goal-shaped runs, and evaluate against a golden goal set before
// publishing. Replaces the training/retraining section on the capability
// detail page, the same way GenerativeSection does for LLM capabilities.
export function AgentSection({ capabilityId }: { capabilityId: string }) {
  return (
    <section>
      <h2 className="text-title">Agent configuration</h2>
      <p className="mt-1 text-sm text-muted-foreground">
        A goal-shaped plan→tool→observe loop over a pinned LLM adapter. Every run is fully traced;
        consequential tool calls always require human approval.
      </p>
      <div className="mt-4">
        <HealthCard capabilityId={capabilityId} />
      </div>
      <Tabs defaultValue="model" className="mt-4">
        <TabsList>
          <TabsTrigger value="model">Model</TabsTrigger>
          <TabsTrigger value="config">Guardrails</TabsTrigger>
          <TabsTrigger value="tools">Tools</TabsTrigger>
          <TabsTrigger value="runs">Runs</TabsTrigger>
          <TabsTrigger value="evaluation">Evaluation</TabsTrigger>
        </TabsList>
        <TabsContent value="model">
          <ModelPinTab capabilityId={capabilityId} />
        </TabsContent>
        <TabsContent value="config">
          <ConfigTab capabilityId={capabilityId} />
        </TabsContent>
        <TabsContent value="tools">
          <ToolsTab capabilityId={capabilityId} />
        </TabsContent>
        <TabsContent value="runs">
          <RunsTab capabilityId={capabilityId} />
        </TabsContent>
        <TabsContent value="evaluation">
          <EvalTab capabilityId={capabilityId} />
        </TabsContent>
      </Tabs>
    </section>
  )
}
