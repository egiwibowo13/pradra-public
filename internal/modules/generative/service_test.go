package generative

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// memRepo is a tiny in-memory Repository for service tests.
type memRepo struct {
	versions map[uuid.UUID][]*PromptVersion
}

func newMemRepo() *memRepo { return &memRepo{versions: map[uuid.UUID][]*PromptVersion{}} }

func (m *memRepo) Create(_ context.Context, in CreateInput) (*PromptVersion, error) {
	list := m.versions[in.CapabilityID]
	pv := &PromptVersion{
		ID: uuid.New(), CapabilityID: in.CapabilityID, Version: len(list) + 1,
		Template: in.Template, SystemPrompt: in.SystemPrompt,
		GenerationConfig: in.GenerationConfig, Active: in.Activate,
	}
	if in.Activate {
		for _, v := range list {
			v.Active = false
		}
	}
	m.versions[in.CapabilityID] = append(list, pv)
	return pv, nil
}
func (m *memRepo) GetVersion(_ context.Context, cap uuid.UUID, version int) (*PromptVersion, error) {
	for _, v := range m.versions[cap] {
		if v.Version == version {
			return v, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "prompt version not found")
}
func (m *memRepo) GetActive(_ context.Context, cap uuid.UUID) (*PromptVersion, error) {
	for _, v := range m.versions[cap] {
		if v.Active {
			return v, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "no active prompt")
}
func (m *memRepo) List(_ context.Context, p ListParams) ([]*PromptVersion, int, error) {
	l := m.versions[p.CapabilityID]
	return l, len(l), nil
}
func (m *memRepo) Activate(_ context.Context, cap uuid.UUID, version int) (*PromptVersion, error) {
	var target *PromptVersion
	for _, v := range m.versions[cap] {
		if v.Version == version {
			target = v
		}
	}
	if target == nil {
		return nil, domerr.New(domerr.CodeNotFound, "prompt version not found")
	}
	for _, v := range m.versions[cap] {
		v.Active = false
	}
	target.Active = true
	return target, nil
}
func (m *memRepo) Deactivate(_ context.Context, cap uuid.UUID) error {
	for _, v := range m.versions[cap] {
		v.Active = false
	}
	return nil
}

type fakeCaps struct{ cap *ai_capability.Capability }

func (f fakeCaps) Get(context.Context, uuid.UUID) (*ai_capability.Capability, error) {
	return f.cap, nil
}

type fakePins struct{ has bool }

func (f fakePins) HasPin(context.Context, uuid.UUID, int) (bool, error) { return f.has, nil }

type recordingRegistrar struct{ registered, deregistered int }

func (r *recordingRegistrar) Register(context.Context, uuid.UUID, uuid.UUID, string, string) error {
	r.registered++
	return nil
}
func (r *recordingRegistrar) Deregister(context.Context, uuid.UUID) error {
	r.deregistered++
	return nil
}

func genCap(t ai_capability.Type) *ai_capability.Capability {
	return &ai_capability.Capability{
		ID:   uuid.New(),
		Type: t,
		InputSchema: map[string]any{"inputs": []any{
			map[string]any{"name": "doc", "type": "text"},
		}},
		OutputSchema: map[string]any{"outputs": []any{
			map[string]any{"name": "summary", "type": "string"},
		}},
	}
}

func codeOf(err error) domerr.Code {
	if de := domerr.As(err); de != nil {
		return de.Code
	}
	return ""
}

func TestAddVersionRejectsUnknownPlaceholder(t *testing.T) {
	cap := genCap(ai_capability.TypeSummarization)
	s := NewService(newMemRepo())
	s.SetCapabilitySource(fakeCaps{cap: cap})
	_, err := s.AddVersion(context.Background(), CreateInput{
		CapabilityID: cap.ID, Template: "Summarize {{doc}} as {{tone}}",
	})
	if codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for unknown placeholder, got %v", err)
	}
}

func TestAddVersionRejectsNonGenerative(t *testing.T) {
	cap := genCap(ai_capability.TypeClassification)
	s := NewService(newMemRepo())
	s.SetCapabilitySource(fakeCaps{cap: cap})
	_, err := s.AddVersion(context.Background(), CreateInput{CapabilityID: cap.ID, Template: "x {{doc}}"})
	if codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for classic capability, got %v", err)
	}
}

func TestActivateRequiresPin(t *testing.T) {
	cap := genCap(ai_capability.TypeSummarization)
	repo := newMemRepo()
	s := NewService(repo)
	s.SetCapabilitySource(fakeCaps{cap: cap})
	reg := &recordingRegistrar{}
	s.SetRouteRegistrar(reg)
	s.SetPinSource(fakePins{has: false})

	pv, err := s.AddVersion(context.Background(), CreateInput{CapabilityID: cap.ID, Template: "Summarize {{doc}}"})
	if err != nil {
		t.Fatalf("AddVersion: %v", err)
	}
	// No pin → activation refused, no route registered.
	if _, err := s.Activate(context.Background(), cap.ID, pv.Version); codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input activating without pin, got %v", err)
	}
	if reg.registered != 0 {
		t.Errorf("route registered despite missing pin")
	}
}

func TestActivateWithPinRegistersRoute(t *testing.T) {
	cap := genCap(ai_capability.TypeSummarization)
	repo := newMemRepo()
	s := NewService(repo)
	s.SetCapabilitySource(fakeCaps{cap: cap})
	reg := &recordingRegistrar{}
	s.SetRouteRegistrar(reg)
	s.SetPinSource(fakePins{has: true})

	pv, _ := s.AddVersion(context.Background(), CreateInput{CapabilityID: cap.ID, Template: "Summarize {{doc}}"})
	if _, err := s.Activate(context.Background(), cap.ID, pv.Version); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if reg.registered != 1 {
		t.Errorf("expected one route registration, got %d", reg.registered)
	}
	active, err := repo.GetActive(context.Background(), cap.ID)
	if err != nil || active.Version != pv.Version {
		t.Errorf("active = %+v err=%v", active, err)
	}
}

func TestAddVersionExtractionNeedsOutputFields(t *testing.T) {
	cap := genCap(ai_capability.TypeExtraction)
	cap.OutputSchema = map[string]any{} // no outputs declared
	s := NewService(newMemRepo())
	s.SetCapabilitySource(fakeCaps{cap: cap})
	_, err := s.AddVersion(context.Background(), CreateInput{CapabilityID: cap.ID, Template: "Extract {{doc}}"})
	if codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for extraction without output schema, got %v", err)
	}
}
