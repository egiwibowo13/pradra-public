// Package temporal is the single source of truth for the datetime formats
// AIForge accepts from users, and for canonicalizing them.
//
// Three places have to agree on this list or training and serving silently
// disagree about what a timestamp means:
//
//   - the feature transform evaluator (internal/modules/feature_engineering),
//     which parses datetime columns out of a dataset CSV,
//   - the prediction contract validator (internal/modules/prediction), which
//     validates and canonicalizes temporal request fields, and
//   - the Python runtime's mirror of the evaluator
//     (services/training-runtime/aiforge_runtime/transforms.py).
//
// The first two import this package. The third mirrors it by hand because it
// lives in another process — its `_TIME_FORMATS` must stay in the same order
// as Layouts below.
package temporal

import (
	"fmt"
	"time"
)

// Layouts are the accepted datetime formats, tried in order. Ordering matters:
// the more specific layouts come first so a value carrying a zone or a
// fractional second is not truncated by a looser layout.
var Layouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// Parse parses raw using the accepted layouts and returns it in UTC. A value
// without a zone is read as UTC rather than as local time, so the result does
// not depend on where the server happens to run.
func Parse(raw string) (time.Time, error) {
	for _, layout := range Layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("value %q is not a recognized datetime", raw)
}

// Canonical parses raw and re-renders it as RFC3339 in UTC. Canonicalizing at
// the API boundary means the runtime always sees one format, whichever of the
// accepted layouts the client sent.
func Canonical(raw string) (string, error) {
	t, err := Parse(raw)
	if err != nil {
		return "", err
	}
	return t.Format(time.RFC3339), nil
}
