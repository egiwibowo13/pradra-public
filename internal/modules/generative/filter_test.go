package generative

import "testing"

func TestContentFilterValidateRejectsBadRegex(t *testing.T) {
	f := ContentFilter{Enabled: true, InputPatterns: []string{"("}}
	if d := f.Validate(); len(d) == 0 {
		t.Fatal("expected a detail for an invalid regex")
	}
	if d := (ContentFilter{OutputPatterns: []string{"ok"}}).Validate(); len(d) != 0 {
		t.Errorf("valid pattern flagged: %v", d)
	}
}

func TestCompiledFilterChecks(t *testing.T) {
	f := ContentFilter{
		Enabled:        true,
		InputPatterns:  []string{`(?:^|\s)ssn\b`},
		OutputPatterns: []string{`forbidden`},
	}.compile()

	if _, hit := f.checkInput("my ssn is 123"); !hit {
		t.Error("input pattern should match")
	}
	if _, hit := f.checkInput("nothing sensitive"); hit {
		t.Error("input pattern should not match")
	}
	if _, hit := f.checkOutput("this is FORBIDDEN text"); !hit {
		t.Error("output pattern should match case-insensitively")
	}
}

func TestDisabledFilterNeverHits(t *testing.T) {
	f := ContentFilter{Enabled: false, OutputPatterns: []string{"x"}}.compile()
	if _, hit := f.checkOutput("xxxx"); hit {
		t.Error("disabled filter must not hit")
	}
}

func TestBadRegexIsSkippedNotCrashing(t *testing.T) {
	// A pattern that failed Validate but somehow reached compile is skipped, so
	// the serving path never crashes on a malformed stored pattern.
	f := ContentFilter{Enabled: true, OutputPatterns: []string{"(", "good"}}.compile()
	if _, hit := f.checkOutput("good"); !hit {
		t.Error("the valid pattern should still match")
	}
	if _, hit := f.checkOutput("("); hit {
		t.Error("the skipped bad pattern must not match")
	}
}
