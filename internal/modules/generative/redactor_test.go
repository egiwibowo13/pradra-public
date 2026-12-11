package generative

import (
	"strings"
	"testing"
)

func compiled(patterns ...string) compiledFilter {
	return ContentFilter{Enabled: true, OutputPatterns: patterns}.compile()
}

// A forbidden pattern that arrives split across two deltas is the failure mode
// that is easiest to ship by accident: each delta on its own matches nothing.
func TestRedactorHoldsPatternSplitAcrossDeltas(t *testing.T) {
	r := newStreamRedactor(compiled("forbidden"))

	var sent strings.Builder
	blocked := false
	for _, delta := range []string{"here comes something forb", "idden, watch out"} {
		out, b := r.Write(delta)
		sent.WriteString(out)
		if b {
			blocked = true
			break
		}
	}
	if !blocked {
		if _, b := r.Flush(); b {
			blocked = true
		}
	}
	if !blocked {
		t.Fatal("split pattern was not detected")
	}
	if strings.Contains(sent.String(), "forbidden") {
		t.Errorf("flagged text reached the client: %q", sent.String())
	}
	if !strings.Contains(r.Text(), filteredMessage) {
		t.Errorf("stored text should carry the withheld notice, got %q", r.Text())
	}
	// What was stored is exactly what was sent — the audit shows what the user saw.
	if r.Text() != sent.String()+filteredMessage && r.Text() != sent.String() {
		t.Errorf("stored %q does not match sent %q", r.Text(), sent.String())
	}
}

// A hit on the very first delta produces a stream whose content equals the
// non-streaming withheld response exactly.
func TestRedactorBlocksOnFirstDelta(t *testing.T) {
	r := newStreamRedactor(compiled("forbidden"))
	out, blocked := r.Write("forbidden from the start")
	if !blocked {
		t.Fatal("expected a block")
	}
	if out != filteredMessage {
		t.Errorf("expected the fixed replacement, got %q", out)
	}
	if r.Text() != filteredMessage {
		t.Errorf("stored %q, want %q", r.Text(), filteredMessage)
	}
}

// Nothing may stay stuck in the hold buffer when a non-delta event is about to
// be sent: Flush is what makes the tail either delivered or withheld.
func TestRedactorFlushReleasesHeldTail(t *testing.T) {
	r := newStreamRedactor(compiled("forbidden"))
	var sent strings.Builder
	for _, d := range []string{"alpha ", "beta ", "gamma"} {
		out, blocked := r.Write(d)
		if blocked {
			t.Fatal("unexpected block")
		}
		sent.WriteString(out)
	}
	tail, blocked := r.Flush()
	if blocked {
		t.Fatal("unexpected block on flush")
	}
	sent.WriteString(tail)
	if sent.String() != "alpha beta gamma" {
		t.Errorf("client received %q", sent.String())
	}
	if r.Text() != sent.String() {
		t.Errorf("stored %q != sent %q", r.Text(), sent.String())
	}
}

// With no output patterns there is no hold: a short answer must not sit in a
// buffer waiting for a check that will never run.
func TestRedactorWithoutPatternsReleasesImmediately(t *testing.T) {
	r := newStreamRedactor(compiledFilter{})
	out, blocked := r.Write("hello")
	if blocked || out != "hello" {
		t.Fatalf("got (%q, %v), want (%q, false)", out, blocked, "hello")
	}
}

// Releasing must never cut a multi-byte rune in half: the JSON encoder would
// replace the fragment with U+FFFD and the corrupted text is what gets stored.
func TestRedactorNeverSplitsARune(t *testing.T) {
	r := newStreamRedactor(compiled("forbidden"))
	text := strings.Repeat("héllo wörld ", 40)
	var sent strings.Builder
	for i := 0; i < len(text); i += 7 {
		end := i + 7
		if end > len(text) {
			end = len(text)
		}
		out, _ := r.Write(text[i:end])
		sent.WriteString(out)
	}
	tail, _ := r.Flush()
	sent.WriteString(tail)
	if sent.String() != text {
		t.Errorf("stream corrupted the text")
	}
	for _, chunk := range []string{sent.String()} {
		if strings.ContainsRune(chunk, '�') {
			t.Error("replacement character in the released text")
		}
	}
}

// A pattern longer than the hold window is caught by the full-text check at
// flush: the prefix is already out, but the rest is withheld and the answer is
// marked, rather than the pattern being ignored because it was inconvenient.
func TestRedactorCatchesLongSpanAtFlush(t *testing.T) {
	r := newStreamRedactor(compiled("start[\\s\\S]*end"))
	if _, blocked := r.Write("start " + strings.Repeat("x", 5000)); blocked {
		t.Fatal("should not have matched yet")
	}
	_, blocked := r.Write(" end")
	if !blocked {
		if _, b := r.Flush(); !b {
			t.Fatal("long span was never detected")
		}
	}
	if _, hit := r.Blocked(); !hit {
		t.Error("redactor should report the hit")
	}
}
