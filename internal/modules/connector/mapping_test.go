package connector

import (
	"io"
	"strings"
	"testing"
)

func readAll(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(b)
}

func TestApplySchemaMappingRenamesHeader(t *testing.T) {
	src := io.NopCloser(strings.NewReader("old_a,keep,old_b\n1,2,3\n4,5,6\n"))
	out, err := applySchemaMapping(src, map[string]string{"old_a": "a", "old_b": "b"})
	if err != nil {
		t.Fatalf("applySchemaMapping: %v", err)
	}
	got := readAll(t, out)
	want := "a,keep,b\n1,2,3\n4,5,6\n"
	if got != want {
		t.Fatalf("mapped CSV = %q, want %q", got, want)
	}
}

func TestApplySchemaMappingEmptyIsPassthrough(t *testing.T) {
	src := io.NopCloser(strings.NewReader("a,b\n1,2\n"))
	out, err := applySchemaMapping(src, nil)
	if err != nil {
		t.Fatalf("applySchemaMapping: %v", err)
	}
	// Same underlying reader is returned untouched.
	if out != src {
		t.Fatal("empty mapping should return the original reader")
	}
	if got := readAll(t, out); got != "a,b\n1,2\n" {
		t.Fatalf("passthrough changed data: %q", got)
	}
}
