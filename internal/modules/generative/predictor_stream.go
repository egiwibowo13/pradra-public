package generative

import (
	"context"
	stderrors "errors"

	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	"github.com/aiforge/aiforge/internal/modules/prediction"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// PredictStream serves a generative capability as a stream (P-205).
//
// It is deliberately the same sequence as Predict — active prompt → pinned model
// → retrieval → input filter → conversation replay → generate — with one
// difference: the answer leaves through a redactor as it is produced instead of
// being checked once at the end. Everything before the model call is identical,
// so a capability behaves the same on both endpoints right up to the first byte.
//
// The response it returns carries the concatenated released text, so the
// prediction service records to history and to the transcript exactly what the
// client received.
func (p *Predictor) PredictStream(ctx context.Context, req prediction.PredictRequest, sink prediction.StreamSink) (*prediction.PredictResponse, error) {
	// An embedding capability returns a vector. There is no partial vector, and a
	// half-delivered one is not a smaller answer — it is a wrong one.
	if req.Route.Type.IsEmbedding() {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"an embedding capability has nothing to stream; use POST /predict/{capability}")
	}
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

	var refs []prediction.RetrievedChunk
	if p.retriever != nil {
		if err := sink.State(httpserver.PhaseRetrieving); err != nil {
			return nil, err
		}
		block, r, rerr := p.retriever.Retrieve(ctx, req.CapabilityID, rendered)
		if rerr != nil {
			return nil, rerr
		}
		if block != "" {
			rendered = block + "\n" + rendered
			refs = r
		}
	}

	filter := p.loadFilter(ctx, req.CapabilityID)
	if pat, hit := filter.checkInput(rendered); hit {
		// Same as the non-streaming path: nothing is generated, no tokens are
		// spent, and the consumer receives the fixed replacement — here as the
		// stream's only delta, so the streamed content equals the non-streamed
		// response byte for byte.
		resp := withRefs(p.withheld(req, FilterStageInput, pat, modeladapter.TokenUsage{}, price), refs)
		if err := sink.Delta(filteredMessage); err != nil {
			return nil, err
		}
		return resp, nil
	}

	if req.History != "" {
		rendered = req.History + "\n\n" + rendered
	}

	if err := sink.State(httpserver.PhaseGenerating); err != nil {
		return nil, err
	}

	redactor := newStreamRedactor(filter)
	// An extraction capability streams no text: a half-parsed JSON object is not
	// a partial answer, and emitting one would invite a client to render fields
	// that the contract check may still reject. It streams for latency (first
	// token starts the clock) and delivers its validated fields on `done`.
	stream := !req.Route.Type.IsExtraction()

	res, gerr := modeladapter.GenerateStreaming(ctx, adapter, modeladapter.GenerateRequest{
		ModelIdentifier: modelID, System: pv.SystemPrompt, Prompt: rendered, Config: cfg,
	}, func(delta string) error {
		if !stream {
			return nil
		}
		out, blocked := redactor.Write(delta)
		if out != "" {
			if err := sink.Delta(out); err != nil {
				return err
			}
		}
		if blocked {
			// Stop paying for text that will never be delivered. The already
			// released prefix stands and is what gets stored.
			return errFilterStop
		}
		return nil
	})
	if gerr != nil && !stderrors.Is(gerr, errFilterStop) {
		return nil, gerr
	}
	p.logCall(req.CapabilityID, res.ModelIdentifier, res.Usage)

	if stream {
		// Flush BEFORE the terminal event: the held tail is either released here
		// or withheld here, never left dangling for `done` to close over.
		tail, _ := redactor.Flush()
		if tail != "" {
			if err := sink.Delta(tail); err != nil {
				return nil, err
			}
		}
		if pat, hit := redactor.Blocked(); hit {
			return withRefs(p.streamWithheld(req, pat, redactor.Text(), res.Usage, price), refs), nil
		}
		return withRefs(p.priced(req, map[string]any{p.outputField(req): redactor.Text()}, res.Usage, price), refs), nil
	}

	// Extraction: the full text was buffered by the adapter; check and validate
	// it exactly as the non-streaming path does.
	if pat, hit := filter.checkOutput(res.Text); hit {
		resp := withRefs(p.withheld(req, FilterStageOutput, pat, res.Usage, price), refs)
		if err := sink.Delta(filteredMessage); err != nil {
			return nil, err
		}
		return resp, nil
	}
	outcome := validateExtraction(res.Text, req.Route.OutputSchema)
	if outcome.Unparseable {
		return nil, domerr.New(domerr.CodeInternal, "extraction model did not return valid structured output")
	}
	return withRefs(p.priced(req, outcome.Fields, res.Usage, price), refs), nil
}

// errFilterStop unwinds the streaming callback once content has been withheld.
// It is a control signal, never surfaced to the caller.
var errFilterStop = domerr.New(domerr.CodeInternal, "content filter stopped the stream")

// streamWithheld builds the response for a stream the output filter cut short.
// Unlike the non-streaming withheld response, `sent` is not empty: the prefix
// released before the pattern was recognized has already reached the consumer,
// so the recorded answer is that prefix plus the fixed replacement — the audit
// records what the user actually saw, which is the whole point of storing it.
func (p *Predictor) streamWithheld(req prediction.PredictRequest, pattern, sent string,
	usage modeladapter.TokenUsage, price modeladapter.Pricing) *prediction.PredictResponse {
	p.log.Warn("content filter hit on a stream",
		"capability_id", req.CapabilityID, "stage", string(FilterStageOutput), "pattern", pattern)
	if p.safety != nil {
		p.safety.FilterHit(req.CapabilityID.String(), string(FilterStageOutput))
	}
	return &prediction.PredictResponse{
		CapabilityID: req.CapabilityID,
		Outputs:      map[string]any{p.outputField(req): sent, filteredMarker: true},
		Usage:        prediction.TokenUsage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens},
		CostUSD:      price.Cost(usage.InputTokens, usage.OutputTokens),
	}
}
