// Package secretstore is the central, org-scoped secret store (P-148): named,
// typed secrets sealed once and referenced by id from other modules (model
// adapter API keys, connector DB/S3 credentials) instead of each resource
// keeping its own copy. It is additive alongside those modules' existing
// inline secret_ciphertext columns — nothing here replaces them.
package secretstore

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Type fixes a secret's payload field vocabulary. A consumer resolves by id
// AND expected type, so a db_credential can never be fed to an llm_api_key
// consumer by guessing an id.
type Type string

const (
	TypeLLMAPIKey    Type = "llm_api_key"
	TypeDBCredential Type = "db_credential"
	TypeS3Credential Type = "s3_credential"
	TypeOpaque       Type = "opaque"
)

// Valid reports whether t is a known secret type.
func (t Type) Valid() bool {
	switch t {
	case TypeLLMAPIKey, TypeDBCredential, TypeS3Credential, TypeOpaque:
		return true
	}
	return false
}

func typeList() string {
	return string(TypeLLMAPIKey) + ", " + string(TypeDBCredential) + ", " + string(TypeS3Credential) + ", " + string(TypeOpaque)
}

// Payload is the secret half of a secret (yes): the field vocabulary depends
// on Type. It is never a field on Secret — only ever passed in on create/
// rotate and returned by Resolve to a consumer at call time.
type Payload map[string]string

// requiredFields returns which Payload keys must be non-empty for t.
func requiredFields(t Type) []string {
	switch t {
	case TypeLLMAPIKey:
		return []string{"api_key"}
	case TypeDBCredential:
		return []string{"password"}
	case TypeS3Credential:
		return []string{"access_key", "secret_key"}
	case TypeOpaque:
		return []string{"value"}
	}
	return nil
}

// IsZero reports whether no required field carries a value.
func (p Payload) hasRequired(t Type) bool {
	for _, f := range requiredFields(t) {
		if strings.TrimSpace(p[f]) == "" {
			return false
		}
	}
	return true
}

// hint derives the non-secret metadata shown to a picker UI. It never
// includes full secret material: only a last-4 mask of a secret value, or a
// non-secret field (username, access_key) passed through as-is.
func hint(t Type, p Payload) map[string]string {
	h := map[string]string{}
	switch t {
	case TypeLLMAPIKey:
		h["last4"] = last4(p["api_key"])
	case TypeDBCredential:
		if u := p["username"]; u != "" {
			h["username"] = u
		}
	case TypeS3Credential:
		if ak := p["access_key"]; ak != "" {
			h["access_key"] = ak
		}
		h["last4"] = last4(p["secret_key"])
	case TypeOpaque:
		h["last4"] = last4(p["value"])
	}
	return h
}

func last4(s string) string {
	if len(s) <= 4 {
		return "****"
	}
	return "****" + s[len(s)-4:]
}

// Secret is one stored credential's metadata. The payload is never a field
// here — it is sealed in the DB and surfaced only through Resolve at call
// time, to the consumer that asked for it.
type Secret struct {
	ID    uuid.UUID `json:"id"`
	OrgID uuid.UUID `json:"org_id"`
	Name  string    `json:"name"`
	Type  Type      `json:"type"`
	// Hint is non-secret display metadata (last4, username, ...).
	Hint map[string]string `json:"hint"`

	RotatedAt *time.Time `json:"rotated_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
}

// CreateInput is the validated input for registering a new secret.
type CreateInput struct {
	OrgID     uuid.UUID
	Name      string
	Type      Type
	Payload   Payload
	CreatedBy *uuid.UUID
}

// Normalize trims fields.
func (in *CreateInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
}

// Validate checks required fields. Called after Normalize.
func (in CreateInput) Validate() error {
	if in.Name == "" {
		return fmt.Errorf("name is required")
	}
	if len(in.Name) > 128 {
		return fmt.Errorf("name must be at most 128 characters")
	}
	if !in.Type.Valid() {
		return fmt.Errorf("invalid type %q: allowed types are %s", in.Type, typeList())
	}
	if !in.Payload.hasRequired(in.Type) {
		return fmt.Errorf("payload is missing a required field for type %q: %s", in.Type, strings.Join(requiredFields(in.Type), ", "))
	}
	return nil
}

// RotateInput replaces a secret's payload without changing its name or type.
type RotateInput struct {
	Payload   Payload
	UpdatedBy *uuid.UUID
}

// Validate checks the payload against the secret's own type (passed in by the
// service, which already knows it).
func (in RotateInput) Validate(t Type) error {
	if !in.Payload.hasRequired(t) {
		return fmt.Errorf("payload is missing a required field for type %q: %s", t, strings.Join(requiredFields(t), ", "))
	}
	return nil
}

// RenameInput is a metadata-only edit.
type RenameInput struct {
	Name      string
	UpdatedBy *uuid.UUID
}

// Normalize trims fields.
func (in *RenameInput) Normalize() { in.Name = strings.TrimSpace(in.Name) }

// Validate checks the new name.
func (in RenameInput) Validate() error {
	if in.Name == "" {
		return fmt.Errorf("name is required")
	}
	if len(in.Name) > 128 {
		return fmt.Errorf("name must be at most 128 characters")
	}
	return nil
}

// ListParams paginates an org's secrets, optionally filtered by type (a
// picker only wants secrets of the type it consumes).
type ListParams struct {
	OrgID    uuid.UUID
	Type     Type
	Page     int
	PageSize int
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
