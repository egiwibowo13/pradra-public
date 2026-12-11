package knowledge

import (
	"bytes"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"rsc.io/pdf"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Format is a recognized ingest file format. An unrecognized format is REFUSED,
// never treated as text: a .docx read as text is a zip archive, and embedding
// its bytes produces a source that looks ingested and answers nonsense.
type Format string

const (
	// FormatText covers .txt/.md/.csv and inline content: already text, one
	// unpaginated document.
	FormatText Format = "text"
	// FormatPDF is a PDF read through its text layer. A scanned PDF has no text
	// layer; that is what the quality gate catches.
	FormatPDF Format = "pdf"
)

// minCharsPerPage is the PDF quality gate. Below this average, the file is
// almost certainly page images with no text layer, and the "text" recovered is
// punctuation and font artifacts. Flagging it is the honest answer; embedding
// it would produce a confident-sounding source built on garbage. OCR is
// deliberately out of scope (P-203) — this gate makes its absence VISIBLE.
const minCharsPerPage = 120

// DocPage is one extracted unit of a document. Number is 1-based for a paginated
// format and 0 for an unpaginated one (inline text, .txt, .md, .csv), where 0
// means "this document has no pages", not "page unknown".
type DocPage struct {
	Number int
	Text   string
}

// extraction is the result of reading an uploaded file.
type extraction struct {
	Format Format
	Pages  []DocPage
	// PageCount is 0 for an unpaginated document.
	PageCount int
}

// Text joins every page into one document string (the PII scan and the
// regression path both want the whole content, not the page split).
func (e extraction) Text() string {
	parts := make([]string, 0, len(e.Pages))
	for _, p := range e.Pages {
		parts = append(parts, p.Text)
	}
	return strings.Join(parts, "\n")
}

// textExtensions are the formats that are already text. Everything not listed
// here and not a PDF is refused.
var textExtensions = map[string]string{
	".txt":      "text/plain",
	".md":       "text/markdown",
	".markdown": "text/markdown",
	".csv":      "text/csv",
	".log":      "text/plain",
	".json":     "application/json",
	".yaml":     "application/x-yaml",
	".yml":      "application/x-yaml",
}

// DetectFormat classifies an upload from its filename and its leading bytes,
// returning the format and the mime type to record. It is deliberately cheap so
// the HTTP handler can refuse an unsupported upload SYNCHRONOUSLY with a 422
// instead of accepting it, going async, and failing minutes later.
//
// The content sniff outranks the extension: a .txt that is actually a zip is
// still refused, because the extension is caller-supplied and the bytes are not.
func DetectFormat(filename string, b []byte) (Format, string, error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	if bytes.HasPrefix(b, []byte("%PDF-")) {
		return FormatPDF, "application/pdf", nil
	}
	if ext == ".pdf" {
		// Claimed PDF whose bytes are not a PDF: refuse rather than fall through
		// to the text path, where it would be embedded as binary noise.
		return "", "", domerr.NewWithDetails(domerr.CodeInvalidInput,
			"file is not a valid PDF (missing %PDF- header)",
			domerr.Detail{Field: "file", Issue: "expected a PDF file"})
	}
	if !isProbablyText(b) {
		return "", "", unsupportedFormat(ext)
	}
	mime, ok := textExtensions[ext]
	if !ok {
		if ext == "" {
			// No extension but valid UTF-8 text: accept as plain text. The bytes,
			// not the missing name, are what we trust.
			return FormatText, "text/plain", nil
		}
		return "", "", unsupportedFormat(ext)
	}
	return FormatText, mime, nil
}

func unsupportedFormat(ext string) error {
	name := ext
	if name == "" {
		name = "the uploaded file"
	}
	return domerr.NewWithDetails(domerr.CodeInvalidInput,
		"unsupported file type "+name+"; supported: .txt, .md, .csv, .pdf",
		domerr.Detail{Field: "file", Issue: "unsupported file type " + name})
}

// isProbablyText reports whether the leading bytes look like text: valid UTF-8
// with no NUL bytes. A binary container (docx, xlsx, doc, images) fails both.
func isProbablyText(b []byte) bool {
	head := b
	if len(head) > 8192 {
		head = head[:8192]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	if utf8.Valid(head) {
		return true
	}
	// A multi-byte rune may straddle the cut; retry without the tail.
	if len(head) > 4 {
		return utf8.Valid(head[:len(head)-4])
	}
	return false
}

// Extract turns raw uploaded bytes into pages. It never guesses: an
// unrecognized format was already refused by DetectFormat, and a PDF whose text
// layer is empty is reported as ErrTextLayerEmpty rather than returned as
// whatever fragments could be scraped.
func Extract(format Format, b []byte) (extraction, error) {
	switch format {
	case FormatText:
		return extraction{Format: FormatText, Pages: []DocPage{{Number: 0, Text: string(b)}}}, nil
	case FormatPDF:
		return extractPDF(b)
	}
	return extraction{}, domerr.New(domerr.CodeInvalidInput, "unsupported file type")
}

// ErrTextLayerEmpty marks a PDF that parsed fine but carries (almost) no text —
// the scanned-document case. It is a domain outcome, not a failure: the source
// is flagged with this reason so an operator sees exactly why it is unusable.
var ErrTextLayerEmpty = domerr.New(domerr.CodeInvalidInput,
	"PDF has no usable text layer (average characters per page below the quality gate); "+
		"it is probably a scan and needs OCR before it can be ingested")

func extractPDF(b []byte) (ex extraction, err error) {
	// rsc.io/pdf reports structural problems by panicking in places. A malformed
	// upload must be a 422, never a process crash.
	defer func() {
		if rec := recover(); rec != nil {
			ex = extraction{}
			err = domerr.New(domerr.CodeInvalidInput, fmt.Sprintf("could not read PDF: %v", rec))
		}
	}()

	r, err := pdf.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return extraction{}, domerr.New(domerr.CodeInvalidInput, "could not read PDF: "+err.Error())
	}
	n := r.NumPage()
	if n <= 0 {
		return extraction{}, domerr.New(domerr.CodeInvalidInput, "PDF has no pages")
	}
	pages := make([]DocPage, 0, n)
	total := 0
	for i := 1; i <= n; i++ {
		text := pageText(r, i)
		total += len([]rune(text))
		pages = append(pages, DocPage{Number: i, Text: text})
	}
	// The quality gate is on the AVERAGE, not per page: a 200-page manual with a
	// blank divider page is fine; a 200-page scan is not.
	if total/n < minCharsPerPage {
		return extraction{}, ErrTextLayerEmpty
	}
	return extraction{Format: FormatPDF, Pages: pages, PageCount: n}, nil
}

// pageText reconstructs one page's reading order from its text-showing
// operators: group runs by baseline, order lines top-to-bottom and runs
// left-to-right, and insert a space where a visible gap says one belongs.
//
// This is deliberately NOT layout analysis — no column detection, no table
// reconstruction (explicitly out of scope). It is the ordering a single-column
// document needs, and the quality gate above is what stops a document this
// simple model cannot read from being embedded anyway.
func pageText(r *pdf.Reader, num int) (out string) {
	defer func() {
		if rec := recover(); rec != nil {
			out = ""
		}
	}()
	p := r.Page(num)
	if p.V.IsNull() {
		return ""
	}
	texts := p.Content().Text
	if len(texts) == 0 {
		return ""
	}
	// Group into lines by baseline Y, with a tolerance so a superscript or a
	// slightly shifted glyph does not start a new line.
	type line struct {
		y    float64
		runs []pdf.Text
	}
	var lines []*line
	for _, t := range texts {
		var target *line
		for _, l := range lines {
			tol := math.Max(t.FontSize*0.5, 1.5)
			if math.Abs(l.y-t.Y) <= tol {
				target = l
				break
			}
		}
		if target == nil {
			target = &line{y: t.Y}
			lines = append(lines, target)
		}
		target.runs = append(target.runs, t)
	}
	// Top of the page is the LARGEST Y in PDF user space.
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].y > lines[j].y })

	var b strings.Builder
	for _, l := range lines {
		sort.SliceStable(l.runs, func(i, j int) bool { return l.runs[i].X < l.runs[j].X })
		prevEnd := math.Inf(-1)
		for _, t := range l.runs {
			// A gap wider than a fraction of the font size is a real space; PDFs
			// routinely position words rather than emitting space characters.
			if !math.IsInf(prevEnd, -1) && t.X-prevEnd > t.FontSize*0.2 &&
				!strings.HasPrefix(t.S, " ") {
				b.WriteByte(' ')
			}
			b.WriteString(t.S)
			prevEnd = t.X + t.W
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}
