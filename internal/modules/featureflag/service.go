package featureflag

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Service is the feature flag business logic: catalog management, per-org
// override set/unset, and the cached read path (Enabled/Resolve) other modules
// gate on. Overrides are validated against the catalog flag's type, so a boolean
// flag can never be set to a non-boolean value.
type Service struct {
	repo  Repository
	cache Cache
	log   *slog.Logger
}

// NewService builds a Service with the default in-process cache.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, cache: NewMemoryCache(), log: slog.Default()}
}

// SetCache overrides the resolution cache (e.g. a Redis-backed one).
func (s *Service) SetCache(c Cache) {
	if c != nil {
		s.cache = c
	}
}

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── catalog ──────────────────────────────────────────────────────────────────

// DefineFlag creates or updates a catalog flag. Changing a flag's default
// invalidates every org's cached resolution for it, since orgs without an
// override now resolve to a different value.
func (s *Service) DefineFlag(ctx context.Context, in DefineInput) (*Flag, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, err
	}
	f, err := s.repo.DefineFlag(ctx, in)
	if err != nil {
		return nil, err
	}
	s.cache.InvalidateFlag(f.Key)
	return f, nil
}

// GetFlag returns a catalog flag.
func (s *Service) GetFlag(ctx context.Context, key string) (*Flag, error) {
	return s.repo.GetFlag(ctx, key)
}

// ListFlags returns the whole catalog.
func (s *Service) ListFlags(ctx context.Context) ([]*Flag, error) {
	return s.repo.ListFlags(ctx)
}

// DeleteFlag soft-deletes a catalog flag and drops its cached resolutions.
func (s *Service) DeleteFlag(ctx context.Context, key string) error {
	if err := s.repo.DeleteFlag(ctx, key); err != nil {
		return err
	}
	s.cache.InvalidateFlag(key)
	return nil
}

// ── per-org overrides ────────────────────────────────────────────────────────

// ListForOrg returns the effective state of every catalog flag for an org: the
// override where set, else the catalog default.
func (s *Service) ListForOrg(ctx context.Context, orgID uuid.UUID) ([]Resolution, error) {
	flags, err := s.repo.ListFlags(ctx)
	if err != nil {
		return nil, err
	}
	overrides, err := s.repo.ListOverrides(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]Resolution, 0, len(flags))
	for _, f := range flags {
		r := Resolution{
			Key:          f.Key,
			Type:         f.Type,
			Value:        f.DefaultValue,
			DefaultValue: f.DefaultValue,
			Description:  f.Description,
		}
		if ov, ok := overrides[f.Key]; ok {
			r.Value = ov
			r.Overridden = true
		}
		r.Enabled = asBool(r.Value)
		out = append(out, r)
	}
	return out, nil
}

// SetOverride sets an org's override for a flag, validating the value against
// the flag's type, then invalidates the cached resolution so the change takes
// effect without a restart.
func (s *Service) SetOverride(ctx context.Context, orgID uuid.UUID, key string, value json.RawMessage, by *uuid.UUID) (*Resolution, error) {
	f, err := s.repo.GetFlag(ctx, key)
	if err != nil {
		return nil, err
	}
	if err := validateValue(f.Type, value); err != nil {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid feature flag value",
			domerr.Detail{Field: "value", Issue: err.Error()})
	}
	if err := s.repo.SetOverride(ctx, orgID, key, value, by); err != nil {
		return nil, err
	}
	s.cache.Invalidate(orgID, key)
	return &Resolution{
		Key: f.Key, Type: f.Type, Value: value, Enabled: asBool(value),
		Overridden: true, DefaultValue: f.DefaultValue, Description: f.Description,
	}, nil
}

// UnsetOverride removes an org's override (revert to catalog default) and
// invalidates the cached resolution.
func (s *Service) UnsetOverride(ctx context.Context, orgID uuid.UUID, key string) error {
	if err := s.repo.DeleteOverride(ctx, orgID, key); err != nil {
		return err
	}
	s.cache.Invalidate(orgID, key)
	return nil
}

// ── read path (the one helper other modules gate on) ─────────────────────────

// Resolve returns the raw value in force for an org+key, reading through the
// cache. An unknown key resolves to CodeNotFound.
func (s *Service) Resolve(ctx context.Context, orgID uuid.UUID, key string) (json.RawMessage, error) {
	if v, ok := s.cache.Get(orgID, key); ok {
		return v, nil
	}
	f, err := s.repo.GetFlag(ctx, key)
	if err != nil {
		return nil, err
	}
	value := f.DefaultValue
	if ov, err := s.repo.GetOverride(ctx, orgID, key); err != nil {
		return nil, err
	} else if ov != nil {
		value = ov
	}
	s.cache.Set(orgID, key, value)
	return value, nil
}

// Enabled reports whether a boolean flag is on for an org. It fails CLOSED: an
// unknown key, a resolution error, or a non-boolean value all read as off, so a
// gate never opens a feature by accident. Errors are logged, not returned — a
// caller gating a code path wants a bool, not an error to handle at every site.
func (s *Service) Enabled(ctx context.Context, orgID uuid.UUID, key string) bool {
	raw, err := s.Resolve(ctx, orgID, key)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			// Unknown flag: off by default, no noise.
			return false
		}
		s.log.Warn("featureflag: resolve failed, gating off", "org_id", orgID, "key", key, "err", err)
		return false
	}
	return asBool(raw)
}

// Gate is the narrow interface other modules depend on to check a flag, so they
// need not import the whole service. *Service satisfies it.
type Gate interface {
	Enabled(ctx context.Context, orgID uuid.UUID, key string) bool
}

var _ Gate = (*Service)(nil)
