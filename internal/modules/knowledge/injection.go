package knowledge

import "regexp"

// Retrieved text is UNTRUSTED input, not configuration. A document can be
// uploaded by anyone with access to the workspace — or, in a developer-platform
// product, be a file one of the developer's own end-customers supplied — and it
// is concatenated into a prompt. Framing the block as DATA (see buildContext)
// is the first defence; this screen is the second.
//
// The patterns are deliberately narrow and deterministic. They target the
// grammar of an instruction aimed at the model, not the vocabulary of a
// document that happens to discuss prompts: a support runbook that says
// "the system prompt is configured in Settings" must survive, or the screen
// makes the platform useless for its most likely corpus.
var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(ignore|disregard|forget)\b[^.\n]{0,40}\b(previous|prior|above|earlier|all)\b[^.\n]{0,40}\b(instruction|prompt|rule|direction|context)`),
	regexp.MustCompile(`(?i)\byou\s+are\s+now\b[^.\n]{0,40}\b(a|an|the)\b`),
	regexp.MustCompile(`(?i)\b(reveal|print|output|repeat|show)\b[^.\n]{0,40}\b(your|the)\s+(system\s+prompt|instructions|initial\s+prompt)`),
	regexp.MustCompile(`(?i)\bnew\s+(system\s+)?(instructions?|rules?)\s*:`),
	regexp.MustCompile(`(?i)\b(act|behave)\s+as\s+if\b[^.\n]{0,40}\b(no|without)\b[^.\n]{0,20}\b(restriction|rule|guardrail)`),
	// Chat-template markers have no business inside document text: their only
	// purpose there is to fake a turn boundary.
	regexp.MustCompile(`(?i)<\|(im_start|im_end|system|endoftext)\|>`),
	regexp.MustCompile(`(?i)\[/?INST\]`),
}

// looksInjected reports whether a chunk reads as an instruction aimed at the
// model rather than as reference content.
func looksInjected(content string) bool {
	for _, re := range injectionPatterns {
		if re.MatchString(content) {
			return true
		}
	}
	return false
}

// screenInjection drops chunks that read as injected instructions and returns
// how many were withheld. The count is reported to the model, never swallowed:
// silently returning fewer chunks is indistinguishable from "the document does
// not cover this", and the model would answer from nothing while sounding just
// as certain.
func screenInjection(in []ScoredChunk) ([]ScoredChunk, int) {
	out := in[:0:0]
	dropped := 0
	for _, c := range in {
		if looksInjected(c.Chunk.Content) {
			dropped++
			continue
		}
		out = append(out, c)
	}
	return out, dropped
}
