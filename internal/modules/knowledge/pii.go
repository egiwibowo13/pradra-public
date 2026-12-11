package knowledge

import "regexp"

// PII scanning at ingest is deterministic regex, the same posture as the P-142
// content filter: no model call, no eval, runs over untrusted source text. It is
// a best-effort flag ("this source likely contains PII, acknowledge before
// using"), not a guarantee — a flagged source needs explicit acknowledgment
// before it can be retrieved from (docs future/05 Safety: PII).
var piiPatterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"email", regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)},
	// US SSN, hyphenated: 3-2-4 digits.
	{"ssn", regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)},
	// Credit-card-like: 13-16 digits, optionally grouped by spaces or hyphens.
	{"credit_card", regexp.MustCompile(`\b(?:\d[ \-]?){13,16}\b`)},
	// Phone: +country and/or grouped digits, at least 10 digits total.
	{"phone", regexp.MustCompile(`\+?\d[\d \-().]{8,}\d`)},
}

// scanPII returns the PII classes found in text with match counts. The matched
// substrings are deliberately NOT returned or stored — the scan must not become
// a second copy of the sensitive data it detects.
func scanPII(text string) []PIIFinding {
	var findings []PIIFinding
	for _, p := range piiPatterns {
		if m := p.re.FindAllString(text, -1); len(m) > 0 {
			findings = append(findings, PIIFinding{Kind: p.kind, Count: len(m)})
		}
	}
	return findings
}
