package featureflag

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// FlagType is the value shape a flag carries.
type FlagType string

const (
	// TypeBoolean is an on/off flag; its value is a JSON true/false.
	TypeBoolean FlagType = "boolean"
	// TypeConfig is a structured flag; its value is an arbitrary JSON document
	// (object, array, string, number) the consuming feature interprets.
	TypeConfig FlagType = "config"
)

func (t FlagType) valid() bool { return t == TypeBoolean || t == TypeConfig }

// keyPattern constrains flag keys to lowercase identifiers so a key is safe to
// embed in code, URLs, and audit records without escaping.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,62}$`)

// Flag is a catalog entry: the platform-global definition of one flag. It is not
// tenant-scoped — the catalog is shared; only overrides are per-org.
type Flag struct {
	ID           uuid.UUID       `json:"id"`
	Key          string          `json:"key"`
	Type         FlagType        `json:"type"`
	DefaultValue json.RawMessage `json:"default_value"`
	Description  string          `json:"description"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// DefineInput creates or (by key) updates a catalog flag.
type DefineInput struct {
	Key          string          `json:"key"`
	Type         FlagType        `json:"type"`
	DefaultValue json.RawMessage `json:"default_value,omitempty"`
	Description  string          `json:"description,omitempty"`
}

// Normalize trims and lowercases the key and fills an omitted default with the
// type's off value (false for boolean, null for config).
func (in *DefineInput) Normalize() {
	in.Key = strings.ToLower(strings.TrimSpace(in.Key))
	in.Description = strings.TrimSpace(in.Description)
	if len(in.DefaultValue) == 0 {
		if in.Type == TypeBoolean {
			in.DefaultValue = json.RawMessage("false")
		} else {
			in.DefaultValue = json.RawMessage("null")
		}
	}
}

// Validate rejects a malformed definition with field-level details.
func (in DefineInput) Validate() error {
	var d []domerr.Detail
	if !keyPattern.MatchString(in.Key) {
		d = append(d, domerr.Detail{Field: "key",
			Issue: "must be lowercase alphanumeric/underscore, 2-63 chars, starting with a letter"})
	}
	if !in.Type.valid() {
		d = append(d, domerr.Detail{Field: "type", Issue: "must be 'boolean' or 'config'"})
	}
	if err := validateValue(in.Type, in.DefaultValue); err != nil {
		d = append(d, domerr.Detail{Field: "default_value", Issue: err.Error()})
	}
	if len(d) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid feature flag definition", d...)
	}
	return nil
}

// validateValue checks a raw JSON value matches the flag type: a boolean flag
// must carry a JSON boolean; a config flag may carry any valid JSON.
func validateValue(t FlagType, raw json.RawMessage) error {
	if len(raw) == 0 {
		return fmt.Errorf("value is required")
	}
	if !json.Valid(raw) {
		return fmt.Errorf("value must be valid JSON")
	}
	if t == TypeBoolean {
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return fmt.Errorf("boolean flag value must be true or false")
		}
	}
	return nil
}

// Resolution is the effective state of one flag for one org: the value in force
// (override if set, else the catalog default) and whether an override exists.
type Resolution struct {
	Key          string          `json:"key"`
	Type         FlagType        `json:"type"`
	Value        json.RawMessage `json:"value"`
	Enabled      bool            `json:"enabled"`
	Overridden   bool            `json:"overridden"`
	DefaultValue json.RawMessage `json:"default_value"`
	Description  string          `json:"description"`
}

// asBool interprets a raw value as a boolean; a non-boolean (config flag) is
// "enabled" when it is any non-null JSON value.
func asBool(raw json.RawMessage) bool {
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	return len(raw) > 0 && string(raw) != "null"
}
