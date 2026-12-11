package aiforge

import (
	"encoding/json"
	"fmt"
)

// ErrorDetail is one field-level validation problem in an APIError.
type ErrorDetail struct {
	Field string `json:"field"`
	Issue string `json:"issue"`
}

// APIError is returned when the API responds with a non-2xx status. It carries
// the uniform error envelope (docs/22-api-design.md); callers can branch on Code
// (e.g. "VALIDATION_FAILED") and quote RequestID in a bug report.
type APIError struct {
	Status    int
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	RequestID string        `json:"request_id"`
	Details   []ErrorDetail `json:"details"`
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = e.Code
	}
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", e.Status)
	}
	if e.RequestID != "" {
		return fmt.Sprintf("aiforge: %s (request_id=%s)", msg, e.RequestID)
	}
	return "aiforge: " + msg
}

func parseAPIError(status int, body []byte) *APIError {
	var env struct {
		Error APIError `json:"error"`
	}
	// A non-envelope body (e.g. a proxy 502) leaves the fields zero; Status still
	// tells the caller what happened.
	_ = json.Unmarshal(body, &env)
	env.Error.Status = status
	return &env.Error
}
