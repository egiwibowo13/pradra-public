import { Tabs, TabsContent, TabsList, TabsTrigger } from '../../../components/ui/tabs'
import { isEmbeddingType } from '../../../features/generative/generative'
import { BudgetSummaryCard } from './BudgetSummaryCard'
import { EvaluationTab } from './EvaluationTab'
import { ModelPinTab } from './ModelPinTab'
import { PlaygroundTab } from './PlaygroundTab'
import { PromptsTab } from './PromptsTab'
import { RetrievalTab } from './RetrievalTab'

// GenerativeSection is the authoring surface for a generative capability (P-146):
// pick the pinned model, version prompts, test in the playground, evaluate
// against a golden set (with the safety filter), and cap spend with a budget —
// all without touching the API by hand. A generative capability has no training
// or retraining; this replaces that section on the capability detail page.
export function GenerativeSection({
  capabilityId,
  capabilityType,
}: {
  capabilityId: string
  capabilityType: string
}) {
  const embedding = isEmbeddingType(capabilityType)
  return (
    <section>
      <h2 className="text-title">Generative configuration</h2>
      <p className="mt-1 text-sm text-muted-foreground">
        Served by an LLM adapter + prompt, not a trained model. Configure, test, evaluate, and
        deploy below.
      </p>
      <div className="mt-4">
        <BudgetSummaryCard capabilityId={capabilityId} />
      </div>
      <Tabs defaultValue="model" className="mt-4">
        <TabsList>
          <TabsTrigger value="model">Model</TabsTrigger>
          <TabsTrigger value="prompts">Prompts</TabsTrigger>
          <TabsTrigger value="playground">Playground</TabsTrigger>
          {/* RAG retrieval (P-143) is meaningless for an embedding capability
              (its output is a vector, not a generation over context). */}
          {embedding ? null : <TabsTrigger value="retrieval">Retrieval</TabsTrigger>}
          <TabsTrigger value="evaluation">Evaluation</TabsTrigger>
        </TabsList>
        <TabsContent value="model">
          <ModelPinTab capabilityId={capabilityId} />
        </TabsContent>
        <TabsContent value="prompts">
          <PromptsTab capabilityId={capabilityId} />
        </TabsContent>
        <TabsContent value="playground">
          <PlaygroundTab capabilityId={capabilityId} />
        </TabsContent>
        {embedding ? null : (
          <TabsContent value="retrieval">
            <RetrievalTab capabilityId={capabilityId} />
          </TabsContent>
        )}
        <TabsContent value="evaluation">
          <EvaluationTab capabilityId={capabilityId} />
        </TabsContent>
      </Tabs>
      {embedding ? (
        <p className="mt-2 text-xs text-muted-foreground">
          Embedding capability: the prompt renders the text to embed; the output is a vector.
        </p>
      ) : null}
    </section>
  )
}
