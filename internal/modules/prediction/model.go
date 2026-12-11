package prediction

import (
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// Route is a generated prediction endpoint for a deployed capability. It holds
// the capability's input/output contract so requests can be validated and
// responses shaped without any hand-written per-capability code.
type Route struct {
	CapabilityID uuid.UUID `json:"capability_id"`
	DeploymentID uuid.UUID `json:"deployment_id"`
	Endpoint     string    `json:"endpoint"`
	// Type dispatches the serving path: a generative type (P-141) routes to the
	// LLM adapter + prompt, a classic one to the ML inference runtime. A REST
	// consumer sees neither — the request/response envelope is identical.
	Type         ai_capability.Type `json:"type"`
	InputSchema  map[string]any     `json:"input_schema"`
	OutputSchema map[string]any     `json:"output_schema"`
	// ArtifactRef is the object-storage key of the deployed model binary the
	// inference runtime loads. Kept out of the JSON so storage keys are not
	// leaked to API consumers.
	ArtifactRef string `json:"-"`
}

// PredictRequest is a validated inference request routed to the runtime.
type PredictRequest struct {
	CapabilityID uuid.UUID      `json:"capability_id"`
	Inputs       map[string]any `json:"inputs"`
	Route        Route          `json:"-"`
	// SessionID is the conversation this request belongs to (P-204), or nil. A
	// nil SessionID is the pre-P-204 path in full: no history is loaded, nothing
	// extra is appended to the prompt, and no transcript is written.
	SessionID *uuid.UUID `json:"-"`
	// History is the replay block the session module built for this turn, already
	// bounded and tagged. Empty when there is no session or nothing to replay.
	// The predictor appends it AFTER the static instruction prefix so that prefix
	// stays byte-identical between turns and remains cacheable provider-side.
	History string `json:"-"`
}

// TokenUsage is the metered token spend of one prediction (P-145). Zero for a
// classic ML prediction — only generative capabilities meter tokens.
type TokenUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// Total returns the summed token count.
func (u TokenUsage) Total() int { return u.InputTokens + u.OutputTokens }

// RetrievedChunk is one knowledge chunk a RAG answer drew on (P-143). It is the
// answer's lineage: which source version and chunk fed the model, plus the
// similarity score at retrieval time — recorded to prediction history so a RAG
// answer is explainable after the fact. The chunk text itself is not carried
// here; the ref points back at the stored chunk.
type RetrievedChunk struct {
	ChunkID       uuid.UUID `json:"chunk_id"`
	SourceID      uuid.UUID `json:"source_id"`
	SourceVersion int       `json:"source_version"`
	Ordinal       int       `json:"ordinal"`
	Score         float64   `json:"score"`
}

// PredictResponse is the inference result shaped per the capability contract.
type PredictResponse struct {
	CapabilityID uuid.UUID      `json:"capability_id"`
	Outputs      map[string]any `json:"outputs"`
	// Usage and CostUSD are the metered spend of a generative prediction (P-145),
	// carried back so the service records them to history and the budget guard.
	// Both are zero for a classic ML prediction.
	Usage   TokenUsage `json:"usage"`
	CostUSD float64    `json:"cost_usd"`
	// RetrievedChunks is the RAG chunk lineage for a generative capability with a
	// retrieval binding (P-143); empty for every other prediction.
	RetrievedChunks []RetrievedChunk `json:"retrieved_chunks,omitempty"`
}

// FieldError is a single field-level validation issue against the contract.
type FieldError struct {
	Field string `json:"field"`
	Issue string `json:"issue"`
}

// ValidationError carries the contract validation failures for a request so the
// handler can render a 422 with per-field details (docs/22).
type ValidationError struct {
	Details []FieldError
}

func (e *ValidationError) Error() string { return "request does not match capability contract" }
