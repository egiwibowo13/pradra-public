package retraining

import (
	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// minCooldownSeconds floors the cooldown a caller may configure. A cooldown of
// zero turns a flapping drift score into an unbounded training loop, which
// spends compute and republishes production models until someone notices.
// Sixty seconds is not a sensible production value — it exists so tests and
// demos are not forced to wait, while a literal `0` stays impossible.
const minCooldownSeconds = int64(60)

// Validate checks an upsert input, returning a 422 with per-field details.
func (in UpsertPolicyInput) Validate() error {
	var details []domerr.Detail

	if in.WorkspaceID == (uuid.UUID{}) {
		details = append(details, domerr.Detail{Field: "workspace_id", Issue: "is required"})
	}
	if in.CapabilityID == (uuid.UUID{}) {
		details = append(details, domerr.Detail{Field: "capability_id", Issue: "is required"})
	}
	if !in.ApprovalMode.Valid() {
		details = append(details, domerr.Detail{
			Field: "approval_mode",
			Issue: `must be "automatic" or "approval_required"`,
		})
	}
	if in.MinIntervalSeconds < minCooldownSeconds {
		details = append(details, domerr.Detail{
			Field: "min_interval_seconds",
			Issue: "must be at least 60: a zero cooldown lets a noisy trigger retrain in a loop",
		})
	}
	if in.MaxAutoPromotions != nil && *in.MaxAutoPromotions < 0 {
		details = append(details, domerr.Detail{
			Field: "max_auto_promotions",
			Issue: "must not be negative",
		})
	}
	if in.DriftThreshold <= 0 {
		details = append(details, domerr.Detail{
			Field: "drift_threshold",
			Issue: "must be greater than 0",
		})
	}
	if in.ScheduleEnabled {
		if in.ScheduleIntervalSeconds == nil || *in.ScheduleIntervalSeconds <= 0 {
			details = append(details, domerr.Detail{
				Field: "schedule_interval_seconds",
				Issue: "is required and must be positive when schedule_enabled is true",
			})
		} else if *in.ScheduleIntervalSeconds < minCooldownSeconds {
			details = append(details, domerr.Detail{
				Field: "schedule_interval_seconds",
				Issue: "must be at least 60",
			})
		}
	}

	if len(details) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid retraining policy", details...)
	}
	return nil
}
