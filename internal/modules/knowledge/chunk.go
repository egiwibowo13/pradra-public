package knowledge

import "strings"

// chunkText splits text into overlapping windows of ~size runes with `overlap`
// runes shared between consecutive chunks. The split is deterministic (same
// input + params -> same chunks) so re-ingesting identical content is
// reproducible, and it prefers to break on whitespace so a chunk boundary does
// not fall mid-word. overlap keeps context that straddles a boundary retrievable
// from either side.
//
// It is intentionally simple char-window chunking, not sentence/semantic
// chunking: the plan calls for pgvector first, not a chunking research project.
func chunkText(text string, size, overlap int) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}
	if size <= 0 {
		size = 1000
	}
	if overlap < 0 || overlap >= size {
		overlap = 0
	}
	var chunks []string
	start := 0
	for start < len(runes) {
		end := start + size
		if end >= len(runes) {
			// Final window: take the tail and stop.
			if c := strings.TrimSpace(string(runes[start:])); c != "" {
				chunks = append(chunks, c)
			}
			break
		}
		// Back the boundary up to the last whitespace in the window's tail so we
		// do not cut a word; if there is none, cut at the hard boundary.
		cut := end
		if ws := lastWhitespace(runes, start+size/2, end); ws > start {
			cut = ws
		}
		if c := strings.TrimSpace(string(runes[start:cut])); c != "" {
			chunks = append(chunks, c)
		}
		// Advance keeping `overlap` runes of shared context. Guard forward
		// progress so a pathological cut cannot loop forever.
		next := cut - overlap
		if next <= start {
			next = start + 1
		}
		start = next
	}
	return chunks
}

// lastWhitespace returns the index of the last whitespace rune in [lo, hi), or
// -1 if none. Used to nudge a chunk boundary onto a word gap.
func lastWhitespace(runes []rune, lo, hi int) int {
	if lo < 0 {
		lo = 0
	}
	for i := hi - 1; i >= lo; i-- {
		switch runes[i] {
		case ' ', '\n', '\t', '\r':
			return i
		}
	}
	return -1
}

// pageChunk is one chunk with the page it came from (0 = the document has no
// pages).
type pageChunk struct {
	Text string
	Page int
}

// chunkPages chunks a document page by page so every chunk keeps a truthful
// page number. A chunk is never allowed to span two pages: a citation that says
// "page 7" must be text that is actually on page 7.
//
// For an unpaginated document (inline text, .txt, .md, .csv) there is exactly
// one page, so this reduces to chunkText over the whole content — that
// equivalence is what keeps the pre-P-203 text path producing identical chunks.
func chunkPages(pages []DocPage, size, overlap int) []pageChunk {
	var out []pageChunk
	for _, p := range pages {
		for _, c := range chunkText(p.Text, size, overlap) {
			out = append(out, pageChunk{Text: c, Page: p.Number})
		}
	}
	return out
}

// estimateTokens is a rough token count for accounting/display: whitespace words
// scaled up a little for sub-word tokenization. Not a billing figure — the
// authoritative token spend is what the embedding provider reports.
func estimateTokens(s string) int {
	n := len(strings.Fields(s))
	// ~1.3 tokens per word is a reasonable English-ish approximation.
	return n + n/3
}
