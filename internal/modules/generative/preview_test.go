package generative

import (
	"context"
	"testing"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// TestPreviewGeneration renders a specific (non-active) version and returns the
// model output under the primary output field, without touching the serving path.
func TestPreviewGeneration(t *testing.T) {
	cap := genCap(ai_capability.TypeSummarization)
	repo := newMemRepo()
	s := NewService(repo)
	s.SetCapabilitySource(fakeCaps{cap: cap})
	s.SetModelResolver(fakeResolver{adapter: &fakeAdapter{genText: "short summary"}, modelID: "claude-x"})

	// Two versions; the second is active. Preview must test v1 anyway (draft).
	if _, err := s.AddVersion(context.Background(), CreateInput{CapabilityID: cap.ID, Template: "Summarize {{doc}}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddVersion(context.Background(), CreateInput{CapabilityID: cap.ID, Template: "TLDR {{doc}}", Activate: true}); err != nil {
		t.Fatal(err)
	}

	res, err := s.Preview(context.Background(), cap.ID, 1, map[string]any{"doc": "hello world"})
	if err != nil {
		t.Fatal(err)
	}
	if res.PromptVersion != 1 {
		t.Fatalf("want version 1, got %d", res.PromptVersion)
	}
	if res.RenderedPrompt != "Summarize hello world" {
		t.Fatalf("bad render: %q", res.RenderedPrompt)
	}
	if res.Output["summary"] != "short summary" {
		t.Fatalf("want output under summary, got %v", res.Output)
	}
	if !res.Draft {
		t.Fatal("preview must be marked draft")
	}
	if res.ModelIdentifier != "claude-x" {
		t.Fatalf("want pinned model id, got %q", res.ModelIdentifier)
	}
}

// TestPreviewActiveVersion previews the active version when version == 0.
func TestPreviewActiveVersion(t *testing.T) {
	cap := genCap(ai_capability.TypeSummarization)
	repo := newMemRepo()
	s := NewService(repo)
	s.SetCapabilitySource(fakeCaps{cap: cap})
	s.SetModelResolver(fakeResolver{adapter: &fakeAdapter{genText: "ok"}, modelID: "m"})
	if _, err := s.AddVersion(context.Background(), CreateInput{CapabilityID: cap.ID, Template: "T {{doc}}", Activate: true}); err != nil {
		t.Fatal(err)
	}
	res, err := s.Preview(context.Background(), cap.ID, 0, map[string]any{"doc": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if res.PromptVersion != 1 {
		t.Fatalf("want active version 1, got %d", res.PromptVersion)
	}
}

// TestPreviewRejectsNonGenerative refuses a classic capability.
func TestPreviewRejectsNonGenerative(t *testing.T) {
	cap := genCap(ai_capability.TypeClassification)
	s := NewService(newMemRepo())
	s.SetCapabilitySource(fakeCaps{cap: cap})
	s.SetModelResolver(fakeResolver{adapter: &fakeAdapter{}, modelID: "m"})
	_, err := s.Preview(context.Background(), cap.ID, 1, nil)
	if codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input, got %v", err)
	}
}
