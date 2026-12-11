package knowledge

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// buildPDF assembles a minimal, valid single-font PDF with one page per entry
// in `pages`, each drawing its lines with a text-showing operator. It exists so
// the PDF path is exercised against real PDF bytes (xref table and all) rather
// than a mock — the failure mode this plan guards against is exactly "the
// bytes parsed differently than we assumed".
func buildPDF(pages [][]string) []byte {
	var objs []string
	// 1: catalog, 2: pages, 3..: per page (page dict + content stream), last: font.
	pageObjNums := make([]int, len(pages))
	next := 3
	for i := range pages {
		pageObjNums[i] = next
		next += 2
	}
	fontNum := next

	kids := make([]string, 0, len(pages))
	for _, n := range pageObjNums {
		kids = append(kids, fmt.Sprintf("%d 0 R", n))
	}
	objs = append(objs, "<</Type/Catalog/Pages 2 0 R>>")
	objs = append(objs, fmt.Sprintf("<</Type/Pages/Kids[%s]/Count %d>>",
		strings.Join(kids, " "), len(pages)))

	for i, lines := range pages {
		content := "BT /F1 12 Tf"
		y := 720
		for _, ln := range lines {
			content += fmt.Sprintf(" 1 0 0 1 72 %d Tm (%s) Tj", y, escapePDF(ln))
			y -= 14
		}
		content += " ET"
		objs = append(objs, fmt.Sprintf(
			"<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Resources<</Font<</F1 %d 0 R>>>>/Contents %d 0 R>>",
			fontNum, pageObjNums[i]+1))
		objs = append(objs, fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(content), content))
	}
	// Widths matter: a PDF encodes a space as an ADVANCE, not as a glyph, so the
	// only way to recover word boundaries is the gap between glyph positions —
	// which is zero unless the font declares widths. A font without them is what
	// a real-world extraction failure looks like.
	widths := make([]string, 0, 95)
	for i := 32; i <= 126; i++ {
		widths = append(widths, "500")
	}
	objs = append(objs, fmt.Sprintf(
		"<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding"+
			"/FirstChar 32/LastChar 126/Widths[%s]>>", strings.Join(widths, " ")))

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, o := range objs {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objs)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return buf.Bytes()
}

func escapePDF(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`)
	return r.Replace(s)
}

func TestDetectFormatRefusesUnknownBinary(t *testing.T) {
	// A .docx is a zip container. Read as text it is byte noise, and embedding
	// that noise is exactly the silent failure this gate exists to stop.
	docx := append([]byte("PK\x03\x04"), make([]byte, 64)...)
	if _, _, err := DetectFormat("handbook.docx", docx); err == nil {
		t.Fatal("expected .docx to be refused, not treated as text")
	}
	// The extension is caller-supplied; the bytes are not. A binary claiming to
	// be .txt is still refused.
	if _, _, err := DetectFormat("notes.txt", docx); err == nil {
		t.Fatal("expected binary content to be refused despite a .txt name")
	}
	// A file claiming .pdf without the header is refused rather than embedded.
	if _, _, err := DetectFormat("manual.pdf", []byte("not really a pdf")); err == nil {
		t.Fatal("expected a fake PDF to be refused")
	}
}

func TestDetectFormatAcceptsText(t *testing.T) {
	for _, name := range []string{"a.txt", "b.md", "c.csv", "no-extension"} {
		f, mime, err := DetectFormat(name, []byte("# Title\n\nsome content"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f != FormatText || mime == "" {
			t.Fatalf("%s: got format %q mime %q", name, f, mime)
		}
	}
	pdf := buildPDF([][]string{{"hello"}})
	f, mime, err := DetectFormat("doc.pdf", pdf)
	if err != nil || f != FormatPDF || mime != "application/pdf" {
		t.Fatalf("pdf detect: %v %q %q", err, f, mime)
	}
}

func TestExtractPDFPagesAndQualityGate(t *testing.T) {
	line := "Step one: shut down the pump before opening valve P-1042 on the manifold."
	pages := [][]string{
		{line, "Step two: bleed the line.", "Step three: verify pressure is zero."},
		{line, "Step four: reopen the valve.", "Step five: log the reading."},
	}
	ex, err := Extract(FormatPDF, buildPDF(pages))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if ex.PageCount != 2 || len(ex.Pages) != 2 {
		t.Fatalf("expected 2 pages, got %d/%d", ex.PageCount, len(ex.Pages))
	}
	if ex.Pages[0].Number != 1 || ex.Pages[1].Number != 2 {
		t.Fatalf("page numbers must be 1-based: %d, %d", ex.Pages[0].Number, ex.Pages[1].Number)
	}
	if !strings.Contains(ex.Pages[0].Text, "P-1042") {
		t.Fatalf("page 1 text lost its content: %q", ex.Pages[0].Text)
	}
	if !strings.Contains(ex.Pages[1].Text, "Step four") {
		t.Fatalf("page 2 text lost its content: %q", ex.Pages[1].Text)
	}
}

func TestExtractPDFEmptyTextLayerIsFlaggedNotEmbedded(t *testing.T) {
	// A scan has page images and (almost) no text. The gate must report it as
	// unusable rather than hand back the few stray characters to be embedded.
	scan := buildPDF([][]string{{"1"}, {"2"}, {"3"}})
	_, err := Extract(FormatPDF, scan)
	if !errors.Is(err, ErrTextLayerEmpty) {
		t.Fatalf("expected ErrTextLayerEmpty, got %v", err)
	}
}

func TestExtractPDFMalformedIsRefusedNotPanicking(t *testing.T) {
	bad := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("garbage\n"), 50)...)
	if _, err := Extract(FormatPDF, bad); err == nil {
		t.Fatal("expected a malformed PDF to be refused")
	}
}
