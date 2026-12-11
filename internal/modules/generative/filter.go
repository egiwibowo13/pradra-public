package generative

import (
	"fmt"
	"regexp"
	"strings"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ContentFilter is the per-capability safety filter (P-142). It is deliberately
// a deterministic pattern matcher, not an LLM: a serving-path filter runs on
// every request, so it must be cheap, explainable, and unable to fail open. The
// patterns are case-insensitive regular expressions applied to the untrusted
// user input (before the model is called) and to the generated output (before it
// reaches the consumer). A hit on either side withholds the output.
type ContentFilter struct {
	Enabled bool `json:"enabled"`
	// InputPatterns match the rendered user content; a hit blocks the request
	// before the model is ever called (cost + safety).
	InputPatterns []string `json:"input_patterns,omitempty"`
	// OutputPatterns match the generated text; a hit withholds it from the caller.
	OutputPatterns []string `json:"output_patterns,omitempty"`
}

// FilterStage names which side of a call a filter hit occurred on.
type FilterStage string

const (
	FilterStageInput  FilterStage = "input"
	FilterStageOutput FilterStage = "output"
)

// Validate rejects an unparseable pattern at save, never at request time (the
// P-089 posture): a bad regex must not turn every live prediction into a 500.
func (f ContentFilter) Validate() []domerr.Detail {
	var details []domerr.Detail
	for i, p := range f.InputPatterns {
		if _, err := regexp.Compile("(?i)" + p); err != nil {
			details = append(details, domerr.Detail{
				Field: fmt.Sprintf("content_filter.input_patterns[%d]", i),
				Issue: "invalid regular expression: " + err.Error(),
			})
		}
	}
	for i, p := range f.OutputPatterns {
		if _, err := regexp.Compile("(?i)" + p); err != nil {
			details = append(details, domerr.Detail{
				Field: fmt.Sprintf("content_filter.output_patterns[%d]", i),
				Issue: "invalid regular expression: " + err.Error(),
			})
		}
	}
	return details
}

// compiledFilter is a ContentFilter with its patterns compiled once so a runner
// or the serving path can check many texts without recompiling.
type compiledFilter struct {
	enabled bool
	input   []*regexp.Regexp
	output  []*regexp.Regexp
}

// compile builds a compiledFilter. Patterns that fail to compile are skipped
// (Validate already refuses them at save; this stays defensive so a row written
// straight to the DB cannot crash the serving path).
func (f ContentFilter) compile() compiledFilter {
	c := compiledFilter{enabled: f.Enabled}
	for _, p := range f.InputPatterns {
		if re, err := regexp.Compile("(?i)" + p); err == nil {
			c.input = append(c.input, re)
		}
	}
	for _, p := range f.OutputPatterns {
		if re, err := regexp.Compile("(?i)" + p); err == nil {
			c.output = append(c.output, re)
		}
	}
	return c
}

// checkInput reports the first input pattern that matches text, or "" for none.
func (c compiledFilter) checkInput(text string) (string, bool) {
	if !c.enabled {
		return "", false
	}
	return firstMatch(c.input, text)
}

// checkOutput reports the first output pattern that matches text, or "" for none.
func (c compiledFilter) checkOutput(text string) (string, bool) {
	if !c.enabled {
		return "", false
	}
	return firstMatch(c.output, text)
}

func firstMatch(res []*regexp.Regexp, text string) (string, bool) {
	for _, re := range res {
		if re.MatchString(text) {
			return re.String(), true
		}
	}
	return "", false
}

// filteredMessage is what a caller receives in place of withheld content. It is
// a fixed, safe string — the flagged text never reaches the consumer.
const filteredMessage = "[response withheld by content filter]"

// isFiltered reports whether an outputs map was produced by a filter hit, so
// history and callers can tell a withheld response from a normal one.
func isFiltered(outputs map[string]any) bool {
	v, _ := outputs[filteredMarker].(bool)
	return v
}

// filteredMarker is the outputs key set to true when content was withheld.
const filteredMarker = "content_filtered"

// normalizeText lowercases and trims, used by both the filter and scorers so the
// two agree on what a "word" is.
func normalizeText(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
