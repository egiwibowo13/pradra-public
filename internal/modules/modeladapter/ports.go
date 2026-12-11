package modeladapter

import "context"

// Adapter is the neutral generation interface every backend implements — open
// and closed weights behind one contract, so switching a capability's model is
// a config change (a re-pin), never a caller rewrite. This is the P-140 core.
//
// Every request carries the exact ModelIdentifier the caller resolved from a
// pin, and every result echoes the exact model that answered, so a generative
// output always traces to a concrete model string rather than "latest".
type Adapter interface {
	// Provider reports which backend this adapter talks to.
	Provider() Provider
	// Generate produces text from a rendered prompt.
	Generate(ctx context.Context, req GenerateRequest) (GenerateResult, error)
	// Embed produces an embedding vector for each input text.
	Embed(ctx context.Context, req EmbedRequest) (EmbedResult, error)
}

// FineTuner is implemented only by adapters whose backend supports fine-tuning
// (P-144). Kept separate from Adapter so a backend that cannot fine-tune does
// not have to stub it; callers type-assert for it.
type FineTuner interface {
	Adapter
	StartFineTune(ctx context.Context, req FineTuneRequest) (FineTuneJob, error)
}

// GenerationConfig is the per-call sampling configuration. In P-141 it is part
// of a capability version; here it is just what one Generate call needs.
type GenerationConfig struct {
	// Temperature is optional; nil defers to the provider default.
	Temperature *float64
	// MaxTokens caps the generated length. Zero defers to a per-provider default.
	MaxTokens int
	// Stop are stop sequences that end generation.
	Stop []string
}

// GenerateRequest is one text-generation call. Prompt is the rendered user
// content (P-141 renders a versioned template into it); System is the optional
// system instruction that separates trusted instructions from untrusted data.
type GenerateRequest struct {
	ModelIdentifier string
	System          string
	Prompt          string
	Config          GenerationConfig
}

// TokenUsage is the metered spend of one call, recorded per prediction (P-141
// cost accounting). Zero when a backend does not report usage.
type TokenUsage struct {
	InputTokens  int
	OutputTokens int
}

// GenerateResult is the outcome of a Generate call. ModelIdentifier echoes the
// exact model that answered — the lineage anchor, not "latest".
type GenerateResult struct {
	ModelIdentifier string
	Text            string
	Usage           TokenUsage
}

// EmbedRequest is one embedding call over a batch of texts.
type EmbedRequest struct {
	ModelIdentifier string
	Inputs          []string
}

// EmbedResult is the outcome of an Embed call: one vector per input, in order.
type EmbedResult struct {
	ModelIdentifier string
	Vectors         [][]float64
	Usage           TokenUsage
}

// FineTuneRequest starts a provider-side fine-tune. Kept minimal in P-140; the
// full flow (dataset upload consent, experiment record) is P-144.
type FineTuneRequest struct {
	ModelIdentifier string
	// TrainingRef points at the prepared training data (object-storage key or a
	// provider-side file id, per backend).
	TrainingRef string
}

// FineTuneJob is a handle to an in-flight fine-tune.
type FineTuneJob struct {
	// ProviderJobID is the backend's job identifier, recorded on the experiment.
	ProviderJobID string
	Status        string
}
