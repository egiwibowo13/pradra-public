package errors

import (
	"errors"
	"testing"
)

func TestErrorFormatting(t *testing.T) {
	e := New(CodeNotFound, "workspace missing")
	if got := e.Error(); got != "not_found: workspace missing" {
		t.Errorf("Error() = %q", got)
	}
}

func TestWrapAndUnwrap(t *testing.T) {
	cause := errors.New("db down")
	e := Wrap(CodeInternal, "fetch failed", cause)
	if !errors.Is(e, cause) {
		t.Errorf("expected errors.Is(e, cause) = true")
	}
	if got := e.Unwrap(); !errors.Is(got, cause) {
		t.Errorf("Unwrap() did not return cause")
	}
}

func TestAsExtraction(t *testing.T) {
	e := New(CodeConflict, "duplicate slug")
	if got := As(e); got != e {
		t.Errorf("As returned %v, want %v", got, e)
	}
	if got := As(errors.New("plain")); got != nil {
		t.Errorf("As on plain error = %v, want nil", got)
	}
}
