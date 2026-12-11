package capability_binding

import (
	"context"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Service contains the business logic for capability ↔ model bindings.
type Service struct {
	repo Repository
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// SetActive makes (capability, model_version) the active binding for the
// capability, deactivating any previous active binding.
func (s *Service) SetActive(ctx context.Context, in SetActiveInput) (*Binding, error) {
	if in.CapabilityID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability_id is required")
	}
	if in.ModelVersionID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "model_version_id is required")
	}
	return s.repo.SetActive(ctx, in)
}

// GetActive returns the currently active binding for a capability, or a
// not-found error if none is active.
func (s *Service) GetActive(ctx context.Context, capabilityID uuid.UUID) (*Binding, error) {
	if capabilityID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability_id is required")
	}
	return s.repo.GetActive(ctx, capabilityID)
}

// ListHistory returns all bindings for a capability (active first), providing
// the binding history.
func (s *Service) ListHistory(ctx context.Context, capabilityID uuid.UUID) ([]*Binding, error) {
	if capabilityID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability_id is required")
	}
	return s.repo.ListByCapability(ctx, capabilityID)
}
