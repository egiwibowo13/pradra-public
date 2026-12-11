// Package errors defines domain error types used across AIForge modules so
// that HTTP handlers can map them to consistent status codes without leaking
// internal details. Keep this package dependency-free.
package errors

import (
	"errors"
	"fmt"
)

// Code is a stable, machine-readable error identifier.
type Code string

const (
	CodeNotFound     Code = "not_found"
	CodeConflict     Code = "conflict"
	CodeInvalidInput Code = "invalid_input"
	CodeUnauthorized Code = "unauthorized"
	CodeForbidden    Code = "forbidden"
	CodeRateLimited  Code = "rate_limited"
	// CodePlanLimitExceeded is returned when creating a resource would exceed
	// the org's subscription plan entitlement (P-190). Maps to HTTP 403.
	CodePlanLimitExceeded Code = "plan_limit_exceeded"
	// CodeEmailUnverified is returned when a user with an unverified email
	// attempts to log in (P-019). Maps to HTTP 403 / EMAIL_UNVERIFIED so the
	// FE can offer to resend the verification link rather than show a generic
	// "account not active" message.
	CodeEmailUnverified Code = "email_unverified"
	// CodeLicenseExpired is returned by a self-hosted box whose license window
	// has ended (P-197). Maps to HTTP 503 / LICENSE_EXPIRED.
	CodeLicenseExpired Code = "license_expired"
	// CodeModelUnavailable is returned when a capability has no serving runtime
	// behind it. The JSON path has always answered 503 / MODEL_UNAVAILABLE via a
	// sentinel error; the streaming path (P-205) reports the same condition
	// inside an event, which needs it as a domain code.
	CodeModelUnavailable Code = "model_unavailable"
	CodeInternal         Code = "internal"
)

// Detail is a single field-level issue attached to a domain error. Handlers
// surface these as the `details` array of the API error envelope (docs/22).
type Detail struct {
	Field string
	Issue string
}

// Error is the canonical domain error returned by modules.
type Error struct {
	Code    Code
	Message string
	Details []Detail
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

// New constructs a new Error without a cause.
func New(code Code, msg string) *Error {
	return &Error{Code: code, Message: msg}
}

// NewWithDetails constructs an Error carrying field-level validation details.
func NewWithDetails(code Code, msg string, details ...Detail) *Error {
	return &Error{Code: code, Message: msg, Details: details}
}

// Wrap wraps cause with a new domain error.
func Wrap(code Code, msg string, cause error) *Error {
	return &Error{Code: code, Message: msg, Cause: cause}
}

// As extracts an *Error from err, returning nil if err is not a domain error.
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}
