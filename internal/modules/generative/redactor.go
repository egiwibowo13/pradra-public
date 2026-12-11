package generative

import (
	"strings"
	"unicode/utf8"
)

// Stream redaction (P-205).
//
// The non-streaming path checks the WHOLE generated text before the consumer
// sees any of it. A stream cannot do that — the text leaves as it arrives — so
// the filter has to run on the flow instead of at the end. The redactor holds
// back a small tail of the answer: text is only released once enough of what
// follows has arrived that a forbidden pattern ending inside the held region
// would already have matched. Without the hold, a pattern split across two
// deltas is emitted before it can ever be recognized, which is the single
// easiest way for this feature to leak.

// minHoldBytes is the smallest tail the redactor keeps unreleased. It bounds the
// typing effect's lag (one hold's worth of characters) against the length of a
// pattern that can straddle a delta boundary.
const minHoldBytes = 64

// maxHoldBytes caps the tail so a pathological pattern cannot turn streaming
// into buffering. A pattern whose MATCH can exceed this length may straddle the
// release point; the flush-time full-text check below is what still catches it,
// at the cost of the prefix already having been sent.
const maxHoldBytes = 4096

// streamRedactor releases model text to a stream only after it is provably past
// the reach of the configured output patterns.
//
// Everything it releases is accumulated in `released`, and that accumulation IS
// what gets persisted to prediction history and the session transcript — so
// "what was stored" and "what was sent" are the same string by construction,
// not by two code paths agreeing.
type streamRedactor struct {
	filter compiledFilter
	hold   int

	released strings.Builder
	pending  strings.Builder

	blocked bool
	pattern string
}

// newStreamRedactor sizes the hold from the configured output patterns: a
// pattern's source length is an imperfect but conservative-enough proxy for how
// many bytes of context matching it needs.
func newStreamRedactor(f compiledFilter) *streamRedactor {
	// No filter, no hold. A capability without output patterns must not pay a
	// hold's worth of latency on every delta for a check that will never run —
	// and for a short answer that hold would be the entire response.
	if !f.enabled || len(f.output) == 0 {
		return &streamRedactor{filter: f}
	}
	hold := minHoldBytes
	for _, re := range f.output {
		if n := len(re.String()) * 2; n > hold {
			hold = n
		}
	}
	if hold > maxHoldBytes {
		hold = maxHoldBytes
	}
	return &streamRedactor{filter: f, hold: hold}
}

// Write takes one model delta and returns the text that may be sent to the
// client now (possibly empty — the delta is being held), plus whether the
// answer has just been withheld.
//
// When it blocks, the returned text is the SAME fixed replacement the
// non-streaming path returns, and it is appended to the released accumulation
// too, so the transcript records exactly what the consumer saw. A hit on the
// very first delta therefore produces a stream byte-identical in content to the
// non-streaming withheld response.
func (r *streamRedactor) Write(delta string) (string, bool) {
	if r.blocked {
		return "", true
	}
	if delta == "" {
		return "", false
	}
	r.pending.WriteString(delta)

	// Check the unreleased tail plus a hold's worth of already-released text:
	// that covers every match lying entirely in unreleased text (the split-delta
	// case) and every match straddling the release point by up to one hold.
	window := tailBytes(r.released.String(), r.hold) + r.pending.String()
	if pat, hit := r.filter.checkOutput(window); hit {
		return r.block(pat), true
	}
	return r.release(), false
}

// Flush releases everything still held and runs the filter over the COMPLETE
// answer — the same check the non-streaming path runs. It must be called before
// any non-delta event is sent (done, error, approval_required); otherwise the
// held tail would either be lost or, worse, escape unchecked right before the
// stream closes.
//
// The full-text check exists because a pattern can match a span longer than the
// hold. Detecting it here is late — the prefix has already been sent — but the
// remainder is withheld, the answer is marked filtered, and the transcript
// records the truncated text rather than the flagged one.
func (r *streamRedactor) Flush() (string, bool) {
	if r.blocked {
		return "", true
	}
	full := r.released.String() + r.pending.String()
	if pat, hit := r.filter.checkOutput(full); hit {
		return r.block(pat), true
	}
	out := r.pending.String()
	r.pending.Reset()
	r.released.WriteString(out)
	return out, false
}

// Text is everything the client has been sent, in order. This is what gets
// persisted.
func (r *streamRedactor) Text() string { return r.released.String() }

// Blocked reports whether the filter withheld content, and which pattern hit.
func (r *streamRedactor) Blocked() (string, bool) { return r.pattern, r.blocked }

// block drops the unreleased tail, records the hit, and emits the fixed
// replacement message as the final piece of text.
func (r *streamRedactor) block(pattern string) string {
	r.blocked = true
	r.pattern = pattern
	r.pending.Reset()
	r.released.WriteString(filteredMessage)
	return filteredMessage
}

// release moves everything past the hold window out of the pending buffer,
// cutting only on a UTF-8 rune boundary: half a multi-byte character would be
// re-encoded as U+FFFD by the JSON encoder, silently corrupting the text that we
// then also store as the transcript.
func (r *streamRedactor) release() string {
	pending := r.pending.String()
	if len(pending) <= r.hold {
		return ""
	}
	cut := runeBoundary(pending, len(pending)-r.hold)
	if cut == 0 {
		return ""
	}
	out := pending[:cut]
	r.pending.Reset()
	r.pending.WriteString(pending[cut:])
	r.released.WriteString(out)
	return out
}

// runeBoundary returns the largest index <= n that starts a rune.
func runeBoundary(s string, n int) int {
	if n >= len(s) {
		return len(s)
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return n
}

// tailBytes returns the last n bytes of s, trimmed forward to a rune boundary.
func tailBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	start := len(s) - n
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
