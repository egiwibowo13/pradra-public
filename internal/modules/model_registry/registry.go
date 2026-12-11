package model_registry

import (
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// PromotionAction is the kind of registry action recorded in history.
type PromotionAction string

const (
	ActionPublish  PromotionAction = "publish"
	ActionActivate PromotionAction = "activate"
	ActionRollback PromotionAction = "rollback"
	ActionArchive  PromotionAction = "archive"
)

// Promotion is one audit row of registry history.
type Promotion struct {
	ID           uuid.UUID       `json:"id"`
	ModelID      uuid.UUID       `json:"model_id"`
	WorkspaceID  uuid.UUID       `json:"workspace_id"`
	Action       PromotionAction `json:"action"`
	FromStage    Stage           `json:"from_stage,omitempty"`
	ToStage      Stage           `json:"to_stage,omitempty"`
	CapabilityID *uuid.UUID      `json:"capability_id,omitempty"`
	Detail       map[string]any  `json:"detail"`
	CreatedBy    *uuid.UUID      `json:"created_by,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
}

// PromotionInput is the input for recording a promotion row.
type PromotionInput struct {
	ModelID      uuid.UUID
	WorkspaceID  uuid.UUID
	Action       PromotionAction
	FromStage    Stage
	ToStage      Stage
	CapabilityID *uuid.UUID
	Detail       map[string]any
	CreatedBy    *uuid.UUID
}

// publishTarget returns the stage a publish moves the model to, following
// the ladder candidate → staging → production (docs/13).
func publishTarget(from Stage) (Stage, error) {
	switch from {
	case StageCandidate:
		return StageStaging, nil
	case StageStaging:
		return StageProduction, nil
	default:
		return "", domerr.New(domerr.CodeInvalidInput,
			"only candidate or staging models can be published (current stage: "+string(from)+")")
	}
}
