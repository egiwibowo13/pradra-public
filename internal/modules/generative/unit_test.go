package generative

import "testing"

func TestPlaceholdersDistinctInOrder(t *testing.T) {
	got := Placeholders("{{a}} {{b}} {{a}} {{ c }}")
	want := []string{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v want %v", got, want)
		}
	}
}

func TestValidateTemplateRejectsUnknownPlaceholder(t *testing.T) {
	schema := map[string]any{"inputs": []any{map[string]any{"name": "doc", "type": "text"}}}
	details := ValidateTemplate("Summarize {{doc}} in {{style}}", schema)
	if len(details) != 1 {
		t.Fatalf("want 1 detail, got %d: %+v", len(details), details)
	}
	if details[0].Field != "template" {
		t.Errorf("field = %s", details[0].Field)
	}
}

func TestValidateTemplateRequiresText(t *testing.T) {
	if d := ValidateTemplate("  ", map[string]any{}); len(d) == 0 {
		t.Fatal("empty template should be rejected")
	}
}

func TestGenerationConfigValidate(t *testing.T) {
	bad := 3.0
	if err := (GenerationConfig{Temperature: &bad}).Validate(); err == nil {
		t.Error("temperature 3 should fail")
	}
	if err := (GenerationConfig{MaxTokens: -1}).Validate(); err == nil {
		t.Error("negative max_tokens should fail")
	}
	ok := 0.7
	if err := (GenerationConfig{Temperature: &ok, MaxTokens: 512}).Validate(); err != nil {
		t.Errorf("valid config errored: %v", err)
	}
}

func TestDiffLines(t *testing.T) {
	lines := diffLines("a\nb\nc", "a\nx\nc")
	// Expect: equal a, remove b, add x, equal c (order may interleave remove/add).
	var eq, add, rem int
	for _, l := range lines {
		switch l.Op {
		case DiffEqual:
			eq++
		case DiffAdd:
			add++
		case DiffRemove:
			rem++
		}
	}
	if eq != 2 || add != 1 || rem != 1 {
		t.Errorf("diff counts eq=%d add=%d rem=%d: %+v", eq, add, rem, lines)
	}
}
