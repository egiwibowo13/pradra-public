package agenttool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Auto-registration (P-200 D2).
//
// An SDK worker declares its tools on connect and the registry upserts them, so
// a developer never leaves their editor to publish a tool. That convenience is
// only safe behind four fences, because without them a process that can connect
// could quietly grant itself capabilities:
//
//  1. DEFINITIONS ONLY, NEVER GRANTS. agent_tool_grants stays human-authored, so
//     a new worker can never widen what a running agent may call.
//  2. WEAKENING side_effect IS REFUSED. consequential → read_only would remove
//     the human-approval gate by editing one string.
//  3. DROPPING permission IS REFUSED. An RBAC requirement never vanishes
//     silently.
//  4. A TOOL MISSING FROM THE MANIFEST IS DISABLED, NOT DELETED. Grants survive,
//     dispatch refuses, and rolling the deploy back restores it.
//
// Plus one boundary rule: a console-authored tool of the same name is never
// taken over by an SDK worker.

// ManifestTool is one tool as declared by a worker.
type ManifestTool struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	InputSchema  map[string]any `json:"input_schema"`
	OutputSchema map[string]any `json:"output_schema"`
	SideEffect   SideEffect     `json:"side_effect_class"`
	CostWeight   float64        `json:"cost_weight"`
	Permission   string         `json:"permission"`
	// Routing is the optional P-206 selection metadata. It is NOT fenced like
	// side_effect and permission are: routing decides what is OFFERED, never what
	// may run, so a worker changing its own keywords cannot widen anything.
	Routing Routing `json:"routing,omitempty"`
}

// RegisterManifestInput is one worker's full declaration for a pool.
type RegisterManifestInput struct {
	OrgID   uuid.UUID
	PoolID  uuid.UUID
	Pool    string
	Tools   []ManifestTool
	ActorID *uuid.UUID
	// Descriptors are the app-context types this product declares (P-206).
	// Registered after the tools, so a descriptor may reference a tool the same
	// manifest just created.
	Descriptors []DescriptorInput
}

// RegisterResult reports what the sweep did, for the worker's log and the audit
// trail. Counts are cheap to assert on in tests and cheap to read in an incident.
type RegisterResult struct {
	Created  []string `json:"created"`
	Updated  []string `json:"updated"`
	Disabled []string `json:"disabled"`
	// Unchanged tools are reported so a worker restart is visibly a no-op.
	Unchanged []string `json:"unchanged"`
	// Descriptors are the app-context types registered in the same handshake.
	Descriptors []string `json:"descriptors,omitempty"`
}

// RegisterManifest reconciles a worker's declared tools against the pool's
// current registry rows. It is idempotent: reconnecting an unchanged worker
// reports everything as unchanged and writes nothing.
func (s *Service) RegisterManifest(ctx context.Context, in RegisterManifestInput) (*RegisterResult, error) {
	existing, err := s.repo.ListByPool(ctx, in.PoolID)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]*Tool, len(existing))
	for _, t := range existing {
		byName[strings.ToLower(t.Name)] = t
	}

	res := &RegisterResult{}
	declared := make(map[string]struct{}, len(in.Tools))

	for _, mt := range in.Tools {
		key := strings.ToLower(strings.TrimSpace(mt.Name))
		if key == "" {
			return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid tool manifest",
				domerr.Detail{Field: "tools[].name", Issue: "is required"})
		}
		declared[key] = struct{}{}

		up := UpsertInput{
			OrgID:        in.OrgID,
			Name:         mt.Name,
			Description:  mt.Description,
			InputSchema:  mt.InputSchema,
			OutputSchema: mt.OutputSchema,
			SideEffect:   mt.SideEffect,
			CostWeight:   mt.CostWeight,
			Permission:   mt.Permission,
			Backing:      BackingExternal,
			BackingRef:   map[string]any{"transport": string(TransportWorker), "pool": in.Pool},
			Status:       StatusEnabled,
			ManagedBy:    ManagedBySDK,
			Routing:      mt.Routing,
			ActorID:      in.ActorID,
		}

		prior, found := byName[key]
		if !found {
			// A console-authored tool elsewhere in the org must not be captured.
			if clash, err := s.repo.GetByName(ctx, in.OrgID, mt.Name); err == nil && clash != nil {
				return nil, domerr.New(domerr.CodeConflict,
					"tool "+mt.Name+" already exists and is not managed by this worker pool")
			}
			if _, err := s.Create(ctx, up); err != nil {
				return nil, err
			}
			res.Created = append(res.Created, mt.Name)
			continue
		}

		if err := checkFences(prior, up); err != nil {
			return nil, err
		}
		if !manifestChanged(prior, up) {
			// Re-enable a tool that was disabled by an earlier sweep, but do not
			// rewrite an otherwise identical definition.
			if prior.Status != StatusEnabled {
				if err := s.repo.SetStatus(ctx, prior.ID, StatusEnabled, in.ActorID); err != nil {
					return nil, err
				}
				res.Updated = append(res.Updated, mt.Name)
				continue
			}
			res.Unchanged = append(res.Unchanged, mt.Name)
			continue
		}
		if _, err := s.Update(ctx, prior.ID, up); err != nil {
			return nil, err
		}
		res.Updated = append(res.Updated, mt.Name)
	}

	// Fence 4: whatever the worker no longer declares is disabled, never deleted.
	for _, t := range existing {
		if _, still := declared[strings.ToLower(t.Name)]; still {
			continue
		}
		if t.Status == StatusDisabled {
			continue
		}
		if err := s.repo.SetStatus(ctx, t.ID, StatusDisabled, in.ActorID); err != nil {
			return nil, err
		}
		res.Disabled = append(res.Disabled, t.Name)
	}

	// App-context descriptors (P-206), registered AFTER the tools so a descriptor
	// may pin or prefetch a tool this very manifest just created. A refused
	// descriptor fails the whole registration rather than being skipped: a
	// half-registered product is exactly the state that produces a screen which
	// silently never grounds.
	if len(in.Descriptors) > 0 {
		descs, err := s.RegisterDescriptors(ctx, in.OrgID, in.Descriptors, in.ActorID)
		if err != nil {
			return nil, err
		}
		for _, d := range descs {
			res.Descriptors = append(res.Descriptors, d.ContextType)
		}
	}

	s.log.Info("agenttool: manifest registered", "pool", in.Pool,
		"created", len(res.Created), "updated", len(res.Updated),
		"disabled", len(res.Disabled), "unchanged", len(res.Unchanged),
		"descriptors", len(res.Descriptors))
	return res, nil
}

// checkFences enforces fences 2 and 3 — the two changes that would silently
// remove a control. Strengthening is always allowed.
func checkFences(prior *Tool, next UpsertInput) error {
	if sideEffectRank(next.SideEffect) < sideEffectRank(prior.SideEffect) {
		return domerr.New(domerr.CodeConflict,
			"tool "+prior.Name+" cannot be weakened from "+string(prior.SideEffect)+
				" to "+string(next.SideEffect)+"; raise it in the console if this is intended")
	}
	if prior.Permission != "" && strings.TrimSpace(next.Permission) == "" {
		return domerr.New(domerr.CodeConflict,
			"tool "+prior.Name+" cannot drop its required permission "+prior.Permission)
	}
	return nil
}

// sideEffectRank orders the classes by how much control they demand, so
// "weaker" is a comparison rather than a table of special cases.
func sideEffectRank(s SideEffect) int {
	switch s {
	case ReadOnly:
		return 0
	case ReversibleWrite:
		return 1
	case Consequential:
		return 2
	}
	// An unknown class is treated as the strongest, so a typo can never be the
	// thing that lowers a gate.
	return 3
}

// manifestChanged reports whether the declaration differs from the stored row
// in any field the worker owns. Comparing first keeps an unchanged reconnect
// from touching updated_at (and from filling the audit log with noise).
func manifestChanged(prior *Tool, next UpsertInput) bool {
	if prior.Description != next.Description ||
		prior.SideEffect != next.SideEffect ||
		prior.CostWeight != next.CostWeight ||
		prior.Permission != next.Permission ||
		prior.Backing != BackingExternal ||
		prior.ManagedBy != ManagedBySDK ||
		!sameRouting(prior.Routing, next.Routing) {
		return true
	}
	return !sameJSONMap(prior.InputSchema, next.InputSchema) ||
		!sameJSONMap(prior.OutputSchema, next.OutputSchema)
}

// sameRouting compares routing metadata in declaration ORDER, not as a set: the
// order is a tie-break input downstream, so reordering keywords is a real change
// even though the same words are present.
func sameRouting(a, b Routing) bool {
	if a.Priority != b.Priority || a.Fallback != b.Fallback {
		return false
	}
	return sameStrings(a.Keywords, b.Keywords) && sameStrings(a.Patterns, b.Patterns)
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// sameJSONMap compares two decoded JSON maps by their canonical encoding.
// encoding/json sorts map keys, so this is stable regardless of the order the
// SDK emitted them in — otherwise every reconnect would look like a change.
func sameJSONMap(a, b map[string]any) bool {
	ab, err1 := json.Marshal(normalizeMap(a))
	bb, err2 := json.Marshal(normalizeMap(b))
	if err1 != nil || err2 != nil {
		// Undecidable: treat as changed and let the upsert re-validate.
		return false
	}
	return string(ab) == string(bb)
}

// normalizeMap treats nil and empty alike, since the DB stores '{}' for both.
func normalizeMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
