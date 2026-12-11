package generative

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// Metric names produced by the generative evaluation runner. They are the keys a
// capability's acceptance_criteria rules reference, so the P-051 gate reads them
// with no change to the rule shape (docs future/05: "rules over named numeric
// metrics"). Kept as constants so the runner and any test agree on the spelling.
const (
	MetricGoldenSetScore      = "golden_set_score"      // headline, per type
	MetricStructuralValidRate = "structural_valid_rate" // extraction/embedding
	MetricExactMatchRate      = "exact_match_rate"      // extraction
	MetricFieldMatchRate      = "field_match_rate"      // extraction
	MetricSimilarityScore     = "similarity_score"      // generation/summarization
	MetricJudgeScore          = "judge_score"           // when a judge is configured
	MetricSafetyFlagRate      = "safety_flag_rate"      // fraction flagged by output filter
)

var tokenRe = regexp.MustCompile(`[a-z0-9]+`)

// tokenize splits text into lowercased alphanumeric tokens. Both the similarity
// scorer and the judge-free comparison use it, so "what is a word" is defined
// once.
func tokenize(s string) []string {
	return tokenRe.FindAllString(normalizeText(s), -1)
}

// jaccardSimilarity is the token-set Jaccard index of two strings in [0,1]. It is
// a deliberately simple, deterministic, non-LLM similarity for the golden-set
// generation metric — the anti-circularity anchor stays independent of any
// judge model. Two empty strings are perfectly similar (1); one empty is 0.
func jaccardSimilarity(a, b string) float64 {
	sa, sb := tokenSet(a), tokenSet(b)
	if len(sa) == 0 && len(sb) == 0 {
		return 1
	}
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	inter := 0
	for tok := range sa {
		if sb[tok] {
			inter++
		}
	}
	union := len(sa) + len(sb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func tokenSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, t := range tokenize(s) {
		out[t] = true
	}
	return out
}

// referenceText pulls the expected text out of a golden example's reference map
// for a generation/summarization capability. It looks under the capability's
// primary output field first, then common fallbacks, so a golden set authored
// against the contract or against a plain {"text": "..."} both work.
func referenceText(reference map[string]any, primaryField string) string {
	for _, key := range []string{primaryField, "reference", "text", "output", ai_capability.DefaultOutputField} {
		if key == "" {
			continue
		}
		if v, ok := reference[key]; ok && v != nil {
			return stringify(v)
		}
	}
	// A bare string reference stored as a single value: use it directly.
	if len(reference) == 1 {
		for _, v := range reference {
			return stringify(v)
		}
	}
	return ""
}

// extractionMatch compares an extraction model's coerced fields against the
// golden reference. It returns the per-field match rate (matched / reference
// fields) and whether every reference field matched exactly. Comparison is
// normalized (trimmed, case-insensitive for strings; numeric equality for
// numbers) — the "fuzzy" side of exact/fuzzy match for extraction. A reference
// with no fields yields rate 1 and exact true (nothing to disagree about).
func extractionMatch(got, reference map[string]any) (rate float64, exact bool) {
	if len(reference) == 0 {
		return 1, true
	}
	matched := 0
	for name, want := range reference {
		if valuesEqual(got[name], want) {
			matched++
		}
	}
	rate = float64(matched) / float64(len(reference))
	return rate, matched == len(reference)
}

// valuesEqual is the normalized equality used for extraction field comparison.
func valuesEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	// Numbers: compare as float64 regardless of int/float/json.Number origin.
	if af, aok := asFloat(a); aok {
		if bf, bok := asFloat(b); bok {
			return af == bf
		}
		return false
	}
	// Everything else: compare normalized string forms.
	return normalizeText(stringify(a)) == normalizeText(stringify(b))
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

// referenceFieldMap coerces a golden example reference into a field map for
// extraction comparison. A reference stored as {"fields": {...}} is unwrapped;
// otherwise the reference map itself is the field map.
func referenceFieldMap(reference map[string]any) map[string]any {
	if inner, ok := reference["fields"].(map[string]any); ok {
		return inner
	}
	return reference
}

// mean averages a slice, returning 0 for an empty slice.
func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

// roundMetric rounds a metric to 6 decimals so the report JSON is stable and a
// gate comparison is not tripped by float noise.
func roundMetric(x float64) float64 {
	return float64(int64(x*1e6+0.5)) / 1e6
}

// parseJudgeScore reads a 0..1 score out of a judge model's reply. A judge is
// asked to answer with a bare number (0..1); this is lenient about surrounding
// prose and about a 0..10 or 0..100 scale, normalizing to [0,1]. Returns false
// when no number is present so a mangled judge reply does not silently score 0.
func parseJudgeScore(raw string) (float64, bool) {
	m := judgeNumRe.FindString(raw)
	if m == "" {
		return 0, false
	}
	var f float64
	if _, err := fmt.Sscanf(m, "%g", &f); err != nil {
		return 0, false
	}
	switch {
	case f < 0:
		return 0, true
	case f <= 1:
		return f, true
	case f <= 10:
		return f / 10, true
	case f <= 100:
		return f / 100, true
	default:
		return 1, true
	}
}

var judgeNumRe = regexp.MustCompile(`-?\d+(\.\d+)?`)

// judgePrompt renders the judge instruction for one example. The rubric is
// trusted (author-written) and goes in the system slot; the candidate output and
// reference are untrusted DATA, clearly delimited, so a candidate output cannot
// hijack the judge (the same injection separation the serving path enforces).
func judgePrompt(rubric, input, candidate, reference string) (system, user string) {
	system = strings.TrimSpace(rubric) + "\n\n" +
		"Score the CANDIDATE answer against the rubric on a scale from 0 to 1. " +
		"Reply with ONLY the number."
	var b strings.Builder
	b.WriteString("INPUT:\n")
	b.WriteString(input)
	if reference != "" {
		b.WriteString("\n\nREFERENCE ANSWER:\n")
		b.WriteString(reference)
	}
	b.WriteString("\n\nCANDIDATE ANSWER:\n")
	b.WriteString(candidate)
	return system, b.String()
}
