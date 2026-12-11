package prediction

import (
	"context"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Streaming serving path (P-205).
//
// The streaming endpoint is a different TRANSPORT for the same serving path, not
// a second serving path: it calls prepare() and complete() — the very functions
// the non-streaming call uses — so the contract validation, the P-145 budget
// gate, prediction history, metered spend and the P-204 conversation turn all
// apply without being re-implemented (and therefore without being able to drift
// out of agreement).

// StreamSink receives a streaming predictor's progress. Implemented by the HTTP
// layer over SSE; the predictor never knows what the transport is.
//
// A sink error means the consumer is gone. It is returned up so generation can
// stop instead of paying a provider for text nobody will read.
type StreamSink interface {
	// State reports a phase change (retrieving / calling_tool / generating).
	State(phase string) error
	// Delta emits a chunk of answer text that has already passed the redactor.
	Delta(text string) error
}

// StreamPredictor is optionally implemented by a Predictor. A predictor that
// does not implement it cannot serve the streaming endpoint — see the dispatch
// predictor, where a classic ML capability is refused rather than degraded: a
// classifier returns one score, and "streaming" it would be theatre.
type StreamPredictor interface {
	PredictStream(ctx context.Context, req PredictRequest, sink StreamSink) (*PredictResponse, error)
}

// PredictStreamInSession serves one prediction as a stream. The returned
// response is the SAME envelope the non-streaming call returns, and its outputs
// hold exactly the concatenation of the deltas the sink received — which is what
// makes "what was stored equals what was sent" true by construction rather than
// by two writers agreeing.
//
// A nil sessionID is the stateless stream; everything about sessions is guarded
// on a non-nil id, as on the non-streaming path.
func (s *Service) PredictStreamInSession(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any,
	userID *uuid.UUID, sessionID *uuid.UUID, sink StreamSink) (*PredictResponse, error) {
	route, inputs, history, err := s.prepare(ctx, capabilityID, inputs, sessionID)
	if err != nil {
		return nil, err
	}
	sp, ok := s.predictor.(StreamPredictor)
	if !ok {
		s.observe(route, statusUnavailable, 0)
		return nil, ErrPredictorUnavailable
	}
	start := time.Now()
	resp, err := sp.PredictStream(ctx, PredictRequest{
		CapabilityID: capabilityID,
		Inputs:       inputs,
		Route:        route,
		SessionID:    sessionID,
		History:      history,
	}, sink)
	// Recording outlives the request context on purpose: a client that hangs up
	// one millisecond after the last delta was flushed still had that answer
	// served, and the transcript must not lose the turn because the socket
	// closed first.
	s.complete(context.WithoutCancel(ctx), route, userID, inputs, sessionID, resp, err, time.Since(start))
	return resp, err
}

// PredictStream dispatches a streaming request on the capability type.
// Generative capabilities stream from the LLM adapter; a classic ML capability
// is refused with an explicit message rather than being handed one fake delta —
// pretending a single score arrives gradually would be a worse answer than "no".
func (d *DispatchPredictor) PredictStream(ctx context.Context, req PredictRequest, sink StreamSink) (*PredictResponse, error) {
	if !req.Route.Type.IsGenerative() {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"streaming is only available for generative capabilities; use POST /predict/{capability}")
	}
	sp, ok := d.generative.(StreamPredictor)
	if !ok {
		return nil, ErrPredictorUnavailable
	}
	return sp.PredictStream(ctx, req, sink)
}
