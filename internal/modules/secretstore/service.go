package secretstore

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Cipher seals and opens a secret's payload at rest. secret.Box satisfies it.
// When nil, the service refuses to store secrets rather than persisting them
// in the clear — the same posture model adapters (P-140) and connectors
// (P-085) take.
type Cipher interface {
	Seal(plaintext []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}

// ReferenceCounter reports how many of a consumer's resources still point at
// a secret by id. Deliberately primitive-only (no secretstore types in the
// signature) so model adapter and connector can implement it without
// importing this package — the same decoupling Cipher already gives us, just
// in the other direction.
type ReferenceCounter interface {
	CountBySecret(ctx context.Context, secretID uuid.UUID) (int, error)
}

// Service is the secret store's business logic: CRUD with payload sealing,
// rotate, and resolution for consumers.
type Service struct {
	repo     Repository
	cipher   Cipher
	counters []ReferenceCounter
	log      *slog.Logger
}

// NewService builds a Service. Collaborators are wired with the Set*/Add*
// methods.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, log: slog.Default()}
}

func (s *Service) SetCipher(c Cipher) { s.cipher = c }

// AddReferenceCounter registers a consumer's in-use counter. Delete sums
// across every registered counter before allowing a secret to go away.
func (s *Service) AddReferenceCounter(rc ReferenceCounter) { s.counters = append(s.counters, rc) }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── payload sealing ──────────────────────────────────────────────────────────

func (s *Service) sealPayload(p Payload) ([]byte, error) {
	if s.cipher == nil {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"secrets cannot be stored: AIFORGE_SECRET_KEY is not configured")
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("secretstore: encode payload: %w", err)
	}
	return s.cipher.Seal(b)
}

func (s *Service) openPayload(sealed []byte) (Payload, error) {
	if s.cipher == nil {
		return nil, domerr.New(domerr.CodeInternal,
			"secret cannot be read: AIFORGE_SECRET_KEY is not configured")
	}
	pt, err := s.cipher.Open(sealed)
	if err != nil {
		return nil, fmt.Errorf("secretstore: open payload: %w", err)
	}
	var p Payload
	if err := json.Unmarshal(pt, &p); err != nil {
		return nil, fmt.Errorf("secretstore: decode payload: %w", err)
	}
	return p, nil
}

// ── CRUD ─────────────────────────────────────────────────────────────────────

// Create registers a new secret, sealing its payload before persistence.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Secret, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.OrgID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	sealed, err := s.sealPayload(in.Payload)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, in, sealed, hint(in.Type, in.Payload))
}

// Get returns a secret's metadata (never its payload).
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Secret, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of an org's secrets, optionally filtered by type.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Secret, int, error) {
	if p.OrgID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	return s.repo.List(ctx, p)
}

// Rename edits a secret's display name only.
func (s *Service) Rename(ctx context.Context, id uuid.UUID, in RenameInput) (*Secret, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	return s.repo.Rename(ctx, id, in)
}

// Rotate replaces a secret's payload in place. Never guarded by reference
// count — rotating is always safe, unlike deleting.
func (s *Service) Rotate(ctx context.Context, id uuid.UUID, in RotateInput) (*Secret, error) {
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(existing.Type); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	sealed, err := s.sealPayload(in.Payload)
	if err != nil {
		return nil, err
	}
	return s.repo.Rotate(ctx, id, sealed, hint(existing.Type, in.Payload), in.UpdatedBy)
}

// Delete soft-deletes a secret, refusing while any registered consumer still
// references it by id — deleting it would strand a resource that resolves it
// at call time.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if _, err := s.repo.GetByID(ctx, id); err != nil {
		return err
	}
	total := 0
	for _, rc := range s.counters {
		n, err := rc.CountBySecret(ctx, id)
		if err != nil {
			return err
		}
		total += n
	}
	if total > 0 {
		return domerr.New(domerr.CodeConflict,
			fmt.Sprintf("secret is in use by %d resource(s); update them to a different secret before deleting", total))
	}
	return s.repo.Delete(ctx, id)
}

// ── resolution (consumed by model adapter / connector at call time) ─────────

// Lookup returns a secret's org and type without decrypting it — enough for a
// consumer to validate a reference (cross-tenant + type match) at save time
// without needing the cipher configured just to check.
func (s *Service) Lookup(ctx context.Context, id uuid.UUID) (uuid.UUID, string, error) {
	sec, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return uuid.UUID{}, "", err
	}
	return sec.OrgID, string(sec.Type), nil
}

// Resolve decrypts a secret's payload for a consumer at call time.
// expectedType must match the stored type, so an id alone cannot cross a
// secret from one consumer's vocabulary into another's.
func (s *Service) Resolve(ctx context.Context, id uuid.UUID, expectedType string) (map[string]string, error) {
	sec, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if string(sec.Type) != expectedType {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("secret %q is type %q, expected %q", sec.Name, sec.Type, expectedType))
	}
	sealed, err := s.repo.GetValue(ctx, id)
	if err != nil {
		return nil, err
	}
	p, err := s.openPayload(sealed)
	if err != nil {
		return nil, err
	}
	return map[string]string(p), nil
}
