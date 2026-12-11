package generative

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// CapabilitySource resolves a capability and its type + input/output contract.
// Implemented by *ai_capability.Service.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// RouteRegistrar registers a generative capability's serving route so
// POST /api/v1/predict/{capability} resolves the same way a classic deployment
// does. Implemented by *prediction.Service.
type RouteRegistrar interface {
	Register(ctx context.Context, capabilityID, deploymentID uuid.UUID, endpoint, artifactRef string) error
	Deregister(ctx context.Context, capabilityID uuid.UUID) error
}

// PinSource reports whether a capability version has a model pinned, so
// activation refuses to deploy a prompt with no model behind it.
type PinSource interface {
	HasPin(ctx context.Context, capabilityID uuid.UUID, version int) (bool, error)
}

// EvalGate is the P-142 evaluation gate. Activation of a prompt version is
// blocked unless the version passed its capability's acceptance criteria against
// a succeeded evaluation run — the same gate shape as a classic model's publish
// (P-051). Implemented by *EvalService.
type EvalGate interface {
	Gate(ctx context.Context, capabilityID uuid.UUID, promptVersion int) (*ai_capability.AcceptanceCheck, error)
	GateEnabled(ctx context.Context, capabilityID uuid.UUID) (bool, error)
}

// Service owns versioned prompts for generative capabilities and their
// activation (which registers the serving route).
type Service struct {
	repo   Repository
	caps   CapabilitySource
	pins   PinSource
	routes RouteRegistrar
	gate   EvalGate
	models ModelResolver
	log    *slog.Logger
}

// NewService builds a Service. Collaborators are wired with the Set* methods.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, log: slog.Default()}
}

func (s *Service) SetCapabilitySource(c CapabilitySource) { s.caps = c }
func (s *Service) SetRouteRegistrar(r RouteRegistrar)     { s.routes = r }
func (s *Service) SetPinSource(p PinSource)               { s.pins = p }
func (s *Service) SetGate(g EvalGate)                     { s.gate = g }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// generativeCapability loads a capability and asserts it is a generative type —
// prompts are meaningless on a classic capability.
func (s *Service) generativeCapability(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	if s.caps == nil {
		return nil, domerr.New(domerr.CodeInternal, "capability lookup not configured")
	}
	cap, err := s.caps.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !cap.Type.IsGenerative() {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability is not a generative type")
	}
	return cap, nil
}

// AddVersion validates a new prompt against the capability contract and stores
// it as the next version. Placeholders must reference declared input fields —
// checked at save (P-089 posture), so a broken prompt can never deploy. For an
// extraction capability the output contract is the extraction schema, so it must
// declare at least one output field.
func (s *Service) AddVersion(ctx context.Context, in CreateInput) (*PromptVersion, error) {
	cap, err := s.generativeCapability(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	if details := ValidateTemplate(in.Template, cap.InputSchema); len(details) > 0 {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid prompt template", details...)
	}
	if err := in.GenerationConfig.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if cap.Type.IsExtraction() && len(ai_capability.InputFields(map[string]any{"inputs": cap.OutputSchema["outputs"]})) == 0 {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"an extraction capability must declare output fields (the extraction schema) before a prompt is added")
	}
	// A brand-new prompt version has no evaluation yet. When the capability has an
	// acceptance gate (P-142), refuse create-and-activate: the version must be
	// evaluated before it can serve, so it is created inactive, evaluated, then
	// activated. Without a gate (no acceptance criteria) create-and-activate stays
	// the P-141 convenience path.
	if in.Activate && s.gate != nil {
		enabled, err := s.gate.GateEnabled(ctx, in.CapabilityID)
		if err != nil {
			return nil, err
		}
		if enabled {
			return nil, domerr.New(domerr.CodeInvalidInput,
				"this capability has an acceptance gate: create the prompt version, run an evaluation, then activate it")
		}
	}
	pv, err := s.repo.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	if in.Activate {
		if err := s.registerRoute(ctx, in.CapabilityID, pv); err != nil {
			return nil, err
		}
	}
	return pv, nil
}

// ListVersions returns a page of a capability's prompt versions.
func (s *Service) ListVersions(ctx context.Context, p ListParams) ([]*PromptVersion, int, error) {
	return s.repo.List(ctx, p)
}

// GetVersion returns one prompt version.
func (s *Service) GetVersion(ctx context.Context, capabilityID uuid.UUID, version int) (*PromptVersion, error) {
	return s.repo.GetVersion(ctx, capabilityID, version)
}

// Diff returns the line-level diff between two prompt versions.
func (s *Service) Diff(ctx context.Context, capabilityID uuid.UUID, from, to int) (*PromptDiff, error) {
	a, err := s.repo.GetVersion(ctx, capabilityID, from)
	if err != nil {
		return nil, err
	}
	b, err := s.repo.GetVersion(ctx, capabilityID, to)
	if err != nil {
		return nil, err
	}
	return &PromptDiff{
		FromVersion: a.Version,
		ToVersion:   b.Version,
		Lines:       diffLines(a.Template, b.Template),
	}, nil
}

// Activate makes a prompt version the serving one and registers the route. It
// refuses when the capability version has no model pin — a prompt with no model
// behind it cannot serve — and, when an evaluation gate applies (P-142), when the
// version has not passed the capability's acceptance criteria.
func (s *Service) Activate(ctx context.Context, capabilityID uuid.UUID, version int) (*PromptVersion, error) {
	if _, err := s.generativeCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	if s.pins != nil {
		has, err := s.pins.HasPin(ctx, capabilityID, 0)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, domerr.New(domerr.CodeInvalidInput,
				"pin a model adapter to this capability before activating a prompt")
		}
	}
	// P-142 gate: only a prompt version that passed its capability's acceptance
	// criteria against a succeeded evaluation run can serve. Empty criteria pass
	// trivially; criteria with no succeeded eval for THIS version block activation
	// with the failing reasons — prompt edits never deploy unevaluated.
	if s.gate != nil {
		check, err := s.gate.Gate(ctx, capabilityID, version)
		if err != nil {
			return nil, err
		}
		if !check.Passed {
			reason := check.FailureReason()
			if reason == "" {
				reason = "acceptance criteria not met"
			}
			return nil, domerr.New(domerr.CodeInvalidInput, "activation blocked by evaluation gate: "+reason)
		}
	}
	pv, err := s.repo.Activate(ctx, capabilityID, version)
	if err != nil {
		return nil, err
	}
	if err := s.registerRoute(ctx, capabilityID, pv); err != nil {
		return nil, err
	}
	return pv, nil
}

// Deactivate clears the active prompt and removes the serving route.
func (s *Service) Deactivate(ctx context.Context, capabilityID uuid.UUID) error {
	if _, err := s.generativeCapability(ctx, capabilityID); err != nil {
		return err
	}
	if err := s.repo.Deactivate(ctx, capabilityID); err != nil {
		return err
	}
	if s.routes != nil {
		if err := s.routes.Deregister(ctx, capabilityID); err != nil {
			return err
		}
	}
	return nil
}

// registerRoute wires the serving route. The active prompt version's id doubles
// as the "deployment" id for metrics/history attribution; a generative route
// carries no model artifact, so artifactRef is empty and the serving dispatcher
// routes it to the generative predictor on capability type.
func (s *Service) registerRoute(ctx context.Context, capabilityID uuid.UUID, pv *PromptVersion) error {
	if s.routes == nil {
		return nil
	}
	endpoint := "/api/v1/predict/" + capabilityID.String()
	return s.routes.Register(ctx, capabilityID, pv.ID, endpoint, "")
}
