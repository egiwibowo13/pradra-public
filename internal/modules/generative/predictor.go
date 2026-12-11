package generative

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	"github.com/aiforge/aiforge/internal/modules/prediction"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ModelResolver resolves the pinned runtime adapter and the EXACT pinned model
// identifier for a capability version. Implemented by *modeladapter.Service.
type ModelResolver interface {
	ResolveForCapability(ctx context.Context, capabilityID uuid.UUID, version int) (modeladapter.Adapter, string, error)
}

// FilterSource returns a capability's configured content filter for the serving
// path (P-142). Implemented by *EvalService. Optional: a nil source means no
// content filtering.
type FilterSource interface {
	ContentFilter(ctx context.Context, capabilityID uuid.UUID) (ContentFilter, error)
}

// SafetyMetrics counts content-filter hits so a filter is measurable, not just
// logged (docs future/05: "metered as a metric"). Optional.
type SafetyMetrics interface {
	FilterHit(capabilityID, stage string)
}

// PricingSource returns a capability's token pricing so the predictor can attach
// a per-prediction cost (P-145). Implemented by *modeladapter.Service. Optional:
// nil (or an unpriced model) records tokens at zero cost.
type PricingSource interface {
	PriceForCapability(ctx context.Context, capabilityID uuid.UUID, version int) (modeladapter.Pricing, bool, error)
}

// Retriever runs RAG for a capability (P-143): given a query it returns a context
// block to inject into the prompt and the chunk lineage to record. A capability
// with no retrieval binding returns ("", nil, nil), so a non-RAG generative
// capability is unaffected. Implemented by *knowledge.Service. Optional.
type Retriever interface {
	Retrieve(ctx context.Context, capabilityID uuid.UUID, query string) (string, []prediction.RetrievedChunk, error)
}

// Predictor serves generative capabilities. It implements prediction.Predictor,
// so the dispatch predictor can route generative capabilities here while classic
// ones go to the ML runtime — the caller sees one endpoint and one envelope.
type Predictor struct {
	prompts   Repository
	models    ModelResolver
	filters   FilterSource
	safety    SafetyMetrics
	pricing   PricingSource
	retriever Retriever
	log       *slog.Logger
}

// NewPredictor builds a generative predictor.
func NewPredictor(prompts Repository, models ModelResolver) *Predictor {
	return &Predictor{prompts: prompts, models: models, log: slog.Default()}
}

// SetLogger overrides the default logger.
func (p *Predictor) SetLogger(l *slog.Logger) {
	if l != nil {
		p.log = l
	}
}

// SetFilterSource wires the per-capability content filter (P-142). Nil disables
// content filtering.
func (p *Predictor) SetFilterSource(f FilterSource) { p.filters = f }

// SetSafetyMetrics wires the content-filter hit counter.
func (p *Predictor) SetSafetyMetrics(m SafetyMetrics) { p.safety = m }

// SetPricingSource wires per-prediction cost accounting (P-145).
func (p *Predictor) SetPricingSource(s PricingSource) { p.pricing = s }

// SetRetriever wires RAG retrieval (P-143). Nil disables retrieval.
func (p *Predictor) SetRetriever(r Retriever) { p.retriever = r }

// Predict renders the active prompt with the request inputs, calls the pinned
// model, and shapes the result into the capability's output contract. Inputs are
// already contract-validated and canonicalized by the prediction service.
func (p *Predictor) Predict(ctx context.Context, req prediction.PredictRequest) (*prediction.PredictResponse, error) {
	pv, err := p.prompts.GetActive(ctx, req.CapabilityID)
	if err != nil {
		return nil, err
	}
	adapter, modelID, err := p.models.ResolveForCapability(ctx, req.CapabilityID, 0)
	if err != nil {
		return nil, err
	}

	rendered := render(pv.Template, req.Inputs)
	cfg := modeladapter.GenerationConfig{
		Temperature: pv.GenerationConfig.Temperature,
		MaxTokens:   pv.GenerationConfig.MaxTokens,
		Stop:        pv.GenerationConfig.Stop,
	}

	price := p.priceFor(ctx, req.CapabilityID)

	// RAG retrieval (P-143): a non-embedding generative capability with a retrieval
	// binding pulls the top chunks for the rendered query and prepends them as
	// reference DATA (never instructions). The retrieved chunks become the answer's
	// recorded lineage. A capability with no binding retrieves nothing and serves a
	// plain generation. Retrieval runs before the filter so retrieved content is
	// filtered on the input side too.
	var refs []prediction.RetrievedChunk
	if p.retriever != nil && !req.Route.Type.IsEmbedding() {
		block, r, err := p.retriever.Retrieve(ctx, req.CapabilityID, rendered)
		if err != nil {
			return nil, err
		}
		if block != "" {
			rendered = block + "\n" + rendered
			refs = r
		}
	}

	// Content filter (P-142): the untrusted user content is checked before the
	// model is ever called; a hit withholds a safe response without spending an
	// inference. The flagged input never reaches the model — and no tokens spent.
	filter := p.loadFilter(ctx, req.CapabilityID)
	if pat, hit := filter.checkInput(rendered); hit {
		return withRefs(p.withheld(req, FilterStageInput, pat, modeladapter.TokenUsage{}, price), refs), nil
	}

	// Conversation replay (P-204). Prepended to the user prompt — i.e. placed
	// AFTER the long static system prompt — so that prefix stays byte-identical
	// between turns and keeps qualifying for provider-side prompt caching.
	//
	// It is prepended AFTER the input filter deliberately: the replayed text was
	// already filtered when it was first served (and an assistant turn that was
	// withheld is stored as the withheld message, not the flagged text), so
	// re-filtering it could only brick an entire session on one historical hit
	// while adding no safety. The current turn is still filtered above.
	if req.History != "" {
		rendered = req.History + "\n\n" + rendered
	}

	switch {
	case req.Route.Type.IsEmbedding():
		res, err := adapter.Embed(ctx, modeladapter.EmbedRequest{ModelIdentifier: modelID, Inputs: []string{rendered}})
		if err != nil {
			return nil, err
		}
		if len(res.Vectors) != 1 {
			return nil, domerr.New(domerr.CodeInternal, "embedding model returned no vector")
		}
		p.logCall(req.CapabilityID, res.ModelIdentifier, res.Usage)
		return p.priced(req, map[string]any{p.outputField(req): res.Vectors[0]}, res.Usage, price), nil

	case req.Route.Type.IsExtraction():
		res, err := adapter.Generate(ctx, modeladapter.GenerateRequest{
			ModelIdentifier: modelID, System: pv.SystemPrompt, Prompt: rendered, Config: cfg,
		})
		if err != nil {
			return nil, err
		}
		p.logCall(req.CapabilityID, res.ModelIdentifier, res.Usage)
		if pat, hit := filter.checkOutput(res.Text); hit {
			// Tokens were spent before the output was withheld, so the cost counts.
			return withRefs(p.withheld(req, FilterStageOutput, pat, res.Usage, price), refs), nil
		}
		outcome := validateExtraction(res.Text, req.Route.OutputSchema)
		if outcome.Unparseable {
			// Never a bag of guessed fields: a model that did not return the
			// expected structure is a structured failure.
			return nil, domerr.New(domerr.CodeInternal, "extraction model did not return valid structured output")
		}
		return withRefs(p.priced(req, outcome.Fields, res.Usage, price), refs), nil

	default: // text_generation, summarization
		res, err := adapter.Generate(ctx, modeladapter.GenerateRequest{
			ModelIdentifier: modelID, System: pv.SystemPrompt, Prompt: rendered, Config: cfg,
		})
		if err != nil {
			return nil, err
		}
		p.logCall(req.CapabilityID, res.ModelIdentifier, res.Usage)
		if pat, hit := filter.checkOutput(res.Text); hit {
			return withRefs(p.withheld(req, FilterStageOutput, pat, res.Usage, price), refs), nil
		}
		return withRefs(p.priced(req, map[string]any{p.outputField(req): res.Text}, res.Usage, price), refs), nil
	}
}

// withRefs attaches RAG chunk lineage to a response so the prediction service
// records it to history (P-143). A nil refs slice leaves the response unchanged.
func withRefs(resp *prediction.PredictResponse, refs []prediction.RetrievedChunk) *prediction.PredictResponse {
	if resp != nil && len(refs) > 0 {
		resp.RetrievedChunks = refs
	}
	return resp
}

// priced builds a response and attaches the metered token usage + USD cost.
func (p *Predictor) priced(req prediction.PredictRequest, outputs map[string]any, usage modeladapter.TokenUsage, price modeladapter.Pricing) *prediction.PredictResponse {
	return &prediction.PredictResponse{
		CapabilityID: req.CapabilityID,
		Outputs:      outputs,
		Usage:        prediction.TokenUsage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens},
		CostUSD:      price.Cost(usage.InputTokens, usage.OutputTokens),
	}
}

// priceFor loads the capability's token pricing. A missing pricing source or a
// lookup error yields zero pricing (tokens still metered, cost recorded as 0) —
// cost accounting must never fail a prediction.
func (p *Predictor) priceFor(ctx context.Context, capabilityID uuid.UUID) modeladapter.Pricing {
	if p.pricing == nil {
		return modeladapter.Pricing{}
	}
	price, _, err := p.pricing.PriceForCapability(ctx, capabilityID, 0)
	if err != nil {
		p.log.Warn("pricing lookup failed; recording zero cost", "capability_id", capabilityID, "err", err)
		return modeladapter.Pricing{}
	}
	return price
}

// loadFilter loads and compiles the capability's content filter. A load failure
// is logged and serving continues WITHOUT a filter rather than 500-ing every
// prediction on a transient config read — the deterministic filter is best-effort
// safety, not an availability dependency.
func (p *Predictor) loadFilter(ctx context.Context, capabilityID uuid.UUID) compiledFilter {
	if p.filters == nil {
		return compiledFilter{}
	}
	cf, err := p.filters.ContentFilter(ctx, capabilityID)
	if err != nil {
		p.log.Warn("content filter load failed; serving without filter", "capability_id", capabilityID, "err", err)
		return compiledFilter{}
	}
	return cf.compile()
}

// withheld builds the safe response returned on a content-filter hit: the flagged
// content is replaced by a fixed message and marked, the hit is counted and
// logged. The prediction service records the (safe) response to history, so a
// filter hit is both metered and audited, and the flagged content never reaches
// the consumer.
func (p *Predictor) withheld(req prediction.PredictRequest, stage FilterStage, pattern string, usage modeladapter.TokenUsage, price modeladapter.Pricing) *prediction.PredictResponse {
	p.log.Warn("content filter hit", "capability_id", req.CapabilityID, "stage", string(stage), "pattern", pattern)
	if p.safety != nil {
		p.safety.FilterHit(req.CapabilityID.String(), string(stage))
	}
	// An output-stage hit still spent tokens (usage carries them); an input-stage
	// hit spent none. Either way the withheld cost is booked, so metered spend is
	// accurate even when the response is suppressed.
	return &prediction.PredictResponse{
		CapabilityID: req.CapabilityID,
		Outputs:      map[string]any{p.outputField(req): filteredMessage, filteredMarker: true},
		Usage:        prediction.TokenUsage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens},
		CostUSD:      price.Cost(usage.InputTokens, usage.OutputTokens),
	}
}

// outputField is the contract's primary output field name — the same key a
// classic prediction is written under, so history and drift read it identically.
func (p *Predictor) outputField(req prediction.PredictRequest) string {
	return ai_capability.PrimaryOutputField(req.Route.OutputSchema)
}

// logCall records token usage + the exact model that answered. Full token
// accounting in prediction history / cost budgets is a follow-up (docs future/05
// cost control); the lineage line here proves an output traces to a concrete
// model, per P-140.
func (p *Predictor) logCall(capabilityID uuid.UUID, modelID string, usage modeladapter.TokenUsage) {
	p.log.Info("generative prediction served",
		"capability_id", capabilityID, "model", modelID,
		"input_tokens", usage.InputTokens, "output_tokens", usage.OutputTokens)
}
