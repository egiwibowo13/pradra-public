package httpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aiforge/aiforge/internal/pkg/errors"
)

// ErrorCode is a stable, public error code string matching docs/22.
type ErrorCode string

const (
	CodeUnauthorized          ErrorCode = "UNAUTHORIZED"
	CodeForbidden             ErrorCode = "FORBIDDEN"
	CodeNotFound              ErrorCode = "NOT_FOUND"
	CodeConflict              ErrorCode = "CONFLICT"
	CodeValidation            ErrorCode = "VALIDATION_FAILED"
	CodeRateLimited           ErrorCode = "RATE_LIMITED"
	CodePlanLimitExceeded     ErrorCode = "PLAN_LIMIT_EXCEEDED"
	CodeEmailUnverified       ErrorCode = "EMAIL_UNVERIFIED"
	CodeModelUnavailable      ErrorCode = "MODEL_UNAVAILABLE"
	CodeMonitoringUnavailable ErrorCode = "MONITORING_UNAVAILABLE"
	CodeLicenseExpired        ErrorCode = "LICENSE_EXPIRED"
	CodeInternal              ErrorCode = "INTERNAL"
)

// ErrorDetail describes a single field-level issue (docs/22 validation errors).
type ErrorDetail struct {
	Field string `json:"field,omitempty"`
	Issue string `json:"issue,omitempty"`
}

// ErrorEnvelope is the canonical error body per docs/22.
//
//	{ "error": { "code", "message", "request_id", "details": [...] } }
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

type ErrorBody struct {
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	RequestID string        `json:"request_id"`
	Details   []ErrorDetail `json:"details,omitempty"`
}

// WriteError writes an error envelope with the given HTTP status and code.
// The request_id is pulled from ctx when the request-id middleware has run.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code ErrorCode, msg string, details ...ErrorDetail) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorEnvelope{
		Error: ErrorBody{
			Code:      string(code),
			Message:   msg,
			RequestID: RequestIDFromContext(r.Context()),
			Details:   details,
		},
	})
}

// WriteDomainError maps an *errors.Error from internal/pkg/errors to the public
// envelope and status code. Unknown errors become INTERNAL/500.
func WriteDomainError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	if de := errors.As(err); de != nil {
		status, code := mapDomainCode(de.Code)
		details := make([]ErrorDetail, 0, len(de.Details))
		for _, d := range de.Details {
			details = append(details, ErrorDetail{Field: d.Field, Issue: d.Issue})
		}
		WriteError(w, r, status, code, de.Message, details...)
		return
	}
	slog.Default().Error("unhandled internal error", "request_id", RequestIDFromContext(r.Context()), "err", err.Error())
	WriteError(w, r, http.StatusInternalServerError, CodeInternal, "internal server error")
}

// describeError reduces any error to the public (code, message, details)
// triple. Shared by the JSON envelope and the SSE error event (P-205) so a
// failure reads identically whichever transport reported it — an exhausted
// budget is RATE_LIMITED on both.
func describeError(err error) (ErrorCode, string, []ErrorDetail) {
	if de := errors.As(err); de != nil {
		_, code := mapDomainCode(de.Code)
		details := make([]ErrorDetail, 0, len(de.Details))
		for _, d := range de.Details {
			details = append(details, ErrorDetail{Field: d.Field, Issue: d.Issue})
		}
		return code, de.Message, details
	}
	return CodeInternal, "internal server error", nil
}

func mapDomainCode(c errors.Code) (int, ErrorCode) {
	switch c {
	case errors.CodeNotFound:
		return http.StatusNotFound, CodeNotFound
	case errors.CodeConflict:
		return http.StatusConflict, CodeConflict
	case errors.CodeInvalidInput:
		return http.StatusUnprocessableEntity, CodeValidation
	case errors.CodeUnauthorized:
		return http.StatusUnauthorized, CodeUnauthorized
	case errors.CodeForbidden:
		return http.StatusForbidden, CodeForbidden
	case errors.CodeRateLimited:
		return http.StatusTooManyRequests, CodeRateLimited
	case errors.CodePlanLimitExceeded:
		return http.StatusForbidden, CodePlanLimitExceeded
	case errors.CodeEmailUnverified:
		return http.StatusForbidden, CodeEmailUnverified
	case errors.CodeLicenseExpired:
		return http.StatusServiceUnavailable, CodeLicenseExpired
	case errors.CodeModelUnavailable:
		return http.StatusServiceUnavailable, CodeModelUnavailable
	default:
		return http.StatusInternalServerError, CodeInternal
	}
}

// notFoundHandler and methodNotAllowedHandler emit the error envelope for
// routes that fall through chi's default handlers.
func NotFoundHandler(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, CodeNotFound, "resource not found")
}

func MethodNotAllowedHandler(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusMethodNotAllowed, CodeValidation, "method not allowed")
}

// CleanPath is a tiny helper kept for future request normalization.
func CleanPath(p string) string { return strings.TrimSpace(p) }

// ctxKey is an unexported context key type used by middleware.
type ctxKey struct{ name string }

var requestIDKey = ctxKey{"request_id"}

// WithRequestID stores the request id in the context.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestIDFromContext returns the request id or "" if unset.
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}
