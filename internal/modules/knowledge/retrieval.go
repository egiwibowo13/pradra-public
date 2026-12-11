package knowledge

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// RAGConfig are the retrieval budgets (AIFORGE_RAG_*). They are process-level
// defaults; a per-capability binding may still narrow the window it uses.
type RAGConfig struct {
	// SearchLimit is how many seeds each pass fetches before the merge.
	SearchLimit int
	// ContextWindow is how many neighbours to pull on each side of a seed.
	ContextWindow int
	// MaxContextChunks caps the chunks that reach the model after expansion.
	MaxContextChunks int
	// ComprehensiveWindow/ComprehensiveMaxChunks are the wider pair used when
	// the caller asks for a whole procedure rather than a single fact.
	ComprehensiveWindow    int
	ComprehensiveMaxChunks int
	// NeighbourDecay is how much score a neighbour loses per step away from its
	// seed, so an expanded chunk never outranks the chunk that earned it.
	NeighbourDecay float64
	// CitationTTL is how long a citation link stays valid.
	CitationTTL time.Duration
}

// DefaultRAGConfig returns the shipped budgets.
func DefaultRAGConfig() RAGConfig {
	return RAGConfig{
		SearchLimit:            8,
		ContextWindow:          1,
		MaxContextChunks:       12,
		ComprehensiveWindow:    3,
		ComprehensiveMaxChunks: 30,
		NeighbourDecay:         0.1,
		CitationTTL:            15 * time.Minute,
	}
}

func (c RAGConfig) normalized() RAGConfig {
	d := DefaultRAGConfig()
	if c.SearchLimit <= 0 {
		c.SearchLimit = d.SearchLimit
	}
	if c.ContextWindow < 0 {
		c.ContextWindow = d.ContextWindow
	}
	if c.MaxContextChunks <= 0 {
		c.MaxContextChunks = d.MaxContextChunks
	}
	if c.ComprehensiveWindow < 0 {
		c.ComprehensiveWindow = d.ComprehensiveWindow
	}
	if c.ComprehensiveMaxChunks <= 0 {
		c.ComprehensiveMaxChunks = d.ComprehensiveMaxChunks
	}
	if c.NeighbourDecay <= 0 {
		c.NeighbourDecay = d.NeighbourDecay
	}
	if c.CitationTTL <= 0 {
		c.CitationTTL = d.CitationTTL
	}
	return c
}

// budget returns the (window, maxChunks) pair for a mode.
func (c RAGConfig) budget(mode SearchMode) (int, int) {
	if mode == SearchComprehensive {
		return c.ComprehensiveWindow, c.ComprehensiveMaxChunks
	}
	return c.ContextWindow, c.MaxContextChunks
}

// SearchResult is one document search: the chunks to show, plus what was
// withheld. WithheldForInjection is surfaced to the model rather than hidden —
// a silent drop looks to the model like the document simply does not cover the
// question, which is a different and misleading answer.
type SearchResult struct {
	Source               *Source
	Chunks               []ScoredChunk
	WithheldForInjection int
}

// Search runs retrieval over one pinned source version: a vector pass, an
// optional lexical pass, a merge, neighbour expansion, an injection screen, and
// a reading-order sort. It is the single retrieval core — the generative
// capability path, the agent tool and the HTTP endpoint all go through it, so
// they cannot drift apart.
func (s *Service) Search(ctx context.Context, in SearchInput) (SearchResult, error) {
	if strings.TrimSpace(in.Query) == "" {
		return SearchResult{}, domerr.New(domerr.CodeInvalidInput, "query is required")
	}
	src, err := s.repo.GetSource(ctx, in.SourceID)
	if err != nil {
		return SearchResult{}, err
	}
	// Tenant boundary. A source in another workspace answers NOT FOUND, never
	// "no results" — an empty result set would let a caller confirm that a
	// source id exists somewhere else in the platform.
	if in.WorkspaceID != (uuid.UUID{}) && in.WorkspaceID != src.WorkspaceID {
		return SearchResult{}, domerr.New(domerr.CodeNotFound, "knowledge source not found")
	}
	if in.SourceVersion <= 0 {
		in.SourceVersion = src.Version
	}
	if in.SourceVersion <= 0 {
		return SearchResult{}, domerr.New(domerr.CodeInvalidInput, "source has not been ingested")
	}
	if !in.Mode.Valid() {
		in.Mode = SearchNormal
	}
	topK := in.TopK
	if topK <= 0 {
		topK = s.rag.SearchLimit
	}
	defaultWindow, maxChunks := s.rag.budget(in.Mode)
	window := in.ContextWindow
	// A negative window means "use the configured default"; 0 means "seeds
	// only" and is a real, honoured choice — that distinction is what lets a
	// pre-P-203 binding keep expanding nothing.
	if window < 0 {
		window = defaultWindow
	}
	if in.Mode == SearchComprehensive {
		// The mode is a deliberate widening: honour it even when the binding
		// configured a narrow window, but never narrow below it.
		if defaultWindow > window {
			window = defaultWindow
		}
	}

	seeds, err := s.vectorPass(ctx, src, in, topK)
	if err != nil {
		return SearchResult{}, err
	}
	if in.Hybrid {
		lex, err := s.lexicalPass(ctx, src, in, topK)
		if err != nil {
			return SearchResult{}, err
		}
		seeds = mergePasses(seeds, lex)
	}
	// The similarity floor applies to SEEDS only: a neighbour is not claiming to
	// match, it is restoring the reading order around something that did.
	seeds = aboveFloor(seeds, in.MinScore)
	if len(seeds) == 0 {
		return SearchResult{Source: src}, nil
	}

	chunks := seeds
	if window > 0 {
		chunks, err = s.expandNeighbours(ctx, in, src.WorkspaceID, seeds, window)
		if err != nil {
			return SearchResult{}, err
		}
	}

	chunks, withheld := screenInjection(chunks)
	chunks = capByScore(chunks, maxChunks)
	sortForReading(chunks)
	return SearchResult{Source: src, Chunks: chunks, WithheldForInjection: withheld}, nil
}

// vectorPass embeds the query with the SOURCE's pinned embedding model — never
// the capability's generation model — because vectors from two different models
// are not comparable, and comparing them yields confident nonsense.
func (s *Service) vectorPass(ctx context.Context, src *Source, in SearchInput, topK int) ([]ScoredChunk, error) {
	if s.embed == nil {
		return nil, domerr.New(domerr.CodeInternal, "embedding is not configured")
	}
	adapter, _, err := s.embed.Resolve(ctx, src.AdapterID)
	if err != nil {
		return nil, err
	}
	res, err := adapter.Embed(ctx, modeladapter.EmbedRequest{
		ModelIdentifier: src.EmbeddingModel, Inputs: []string{in.Query},
	})
	if err != nil {
		return nil, err
	}
	if len(res.Vectors) != 1 {
		return nil, domerr.New(domerr.CodeInternal, "embedding model returned no query vector")
	}
	return s.repo.Search(ctx, in.SourceID, in.SourceVersion, src.WorkspaceID, res.Vectors[0], topK)
}

// lexicalPass finds chunks containing the query's exact terms. It exists
// because embeddings are good at paraphrase and bad at rare tokens: a part
// number, an error code or a chapter title is often ranked low by cosine
// similarity and found instantly by term overlap.
func (s *Service) lexicalPass(ctx context.Context, src *Source, in SearchInput, topK int) ([]ScoredChunk, error) {
	terms := queryTerms(in.Query)
	if len(terms) == 0 {
		return nil, nil
	}
	// Over-fetch: the SQL side only filters, the ranking below is what decides.
	rows, err := s.repo.SearchLexical(ctx, in.SourceID, in.SourceVersion, src.WorkspaceID, terms, topK*4)
	if err != nil {
		return nil, err
	}
	out := make([]ScoredChunk, 0, len(rows))
	for _, c := range rows {
		score := termOverlap(terms, c.Content)
		if score <= 0 {
			continue
		}
		out = append(out, ScoredChunk{Chunk: c, Score: score, Kind: MatchLexical})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}

// mergePasses unions the two passes. On a collision the VECTOR hit wins: the
// two scores are on different scales (cosine similarity vs term overlap) and
// only one of them is comparable across the whole result set, so keeping the
// lexical score would corrupt the ordering.
func mergePasses(vec, lex []ScoredChunk) []ScoredChunk {
	seen := make(map[uuid.UUID]struct{}, len(vec))
	out := make([]ScoredChunk, 0, len(vec)+len(lex))
	for _, c := range vec {
		seen[c.Chunk.ID] = struct{}{}
		out = append(out, c)
	}
	for _, c := range lex {
		if _, dup := seen[c.Chunk.ID]; dup {
			continue
		}
		seen[c.Chunk.ID] = struct{}{}
		out = append(out, c)
	}
	return out
}

func aboveFloor(in []ScoredChunk, floor float64) []ScoredChunk {
	if floor <= 0 {
		return in
	}
	out := in[:0:0]
	for _, c := range in {
		if c.Score >= floor {
			out = append(out, c)
		}
	}
	return out
}

// expandNeighbours pulls ±window chunks around each seed so a procedure comes
// back whole instead of as its middle step. The read is scoped with the
// caller's OWN pinned (source, version, workspace) triple — the same filter the
// seed search used — so expansion can never widen access beyond what the caller
// could already read.
func (s *Service) expandNeighbours(ctx context.Context, in SearchInput, workspaceID uuid.UUID, seeds []ScoredChunk, window int) ([]ScoredChunk, error) {
	best := make(map[uuid.UUID]ScoredChunk, len(seeds)*(2*window+1))
	for _, sc := range seeds {
		best[sc.Chunk.ID] = sc
	}
	for _, seed := range seeds {
		lo := seed.Chunk.Ordinal - window
		if lo < 0 {
			lo = 0
		}
		hi := seed.Chunk.Ordinal + window
		rows, err := s.repo.Neighbours(ctx, in.SourceID, in.SourceVersion, workspaceID, lo, hi)
		if err != nil {
			return nil, err
		}
		for _, c := range rows {
			dist := c.Ordinal - seed.Chunk.Ordinal
			if dist < 0 {
				dist = -dist
			}
			score := seed.Score - float64(dist)*s.rag.NeighbourDecay
			if score < 0 {
				score = 0
			}
			cur, exists := best[c.ID]
			if exists && (cur.Kind != MatchNeighbour || cur.Score >= score) {
				// A chunk that matched on its own merits keeps its own score and
				// kind; a neighbour keeps the best (nearest) seed's score.
				continue
			}
			best[c.ID] = ScoredChunk{Chunk: c, Score: score, Kind: MatchNeighbour}
		}
	}
	out := make([]ScoredChunk, 0, len(best))
	for _, c := range best {
		out = append(out, c)
	}
	return out, nil
}

// capByScore keeps the highest-scoring n chunks. The cut happens BEFORE the
// reading-order sort, so trimming removes the weakest evidence rather than the
// tail of the document.
func capByScore(in []ScoredChunk, n int) []ScoredChunk {
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Score != in[j].Score {
			return in[i].Score > in[j].Score
		}
		return in[i].Chunk.Ordinal < in[j].Chunk.Ordinal
	})
	if n > 0 && len(in) > n {
		in = in[:n]
	}
	return in
}

// sortForReading orders the final set: the best-scoring document first, and
// within a document the chunks in reading order. Ordering purely by score
// interleaves steps 4, 1, 7 of a procedure and the model reads them in that
// order — the sequence is part of the meaning.
func sortForReading(in []ScoredChunk) {
	type docKey struct {
		source  uuid.UUID
		version int
	}
	bestOf := map[docKey]float64{}
	for _, c := range in {
		k := docKey{c.Chunk.SourceID, c.Chunk.SourceVersion}
		if s, ok := bestOf[k]; !ok || c.Score > s {
			bestOf[k] = c.Score
		}
	}
	sort.SliceStable(in, func(i, j int) bool {
		ki := docKey{in[i].Chunk.SourceID, in[i].Chunk.SourceVersion}
		kj := docKey{in[j].Chunk.SourceID, in[j].Chunk.SourceVersion}
		if ki != kj {
			if bestOf[ki] != bestOf[kj] {
				return bestOf[ki] > bestOf[kj]
			}
			return ki.source.String() < kj.source.String()
		}
		return in[i].Chunk.Ordinal < in[j].Chunk.Ordinal
	})
}

// ── lexical scoring ──────────────────────────────────────────────────────────

// stopwords are dropped from the lexical pass: they match everything, so they
// dilute the overlap score and make every chunk look equally relevant.
var stopwords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {}, "by": {},
	"for": {}, "from": {}, "how": {}, "in": {}, "is": {}, "it": {}, "of": {}, "on": {},
	"or": {}, "that": {}, "the": {}, "to": {}, "was": {}, "what": {}, "when": {},
	"where": {}, "which": {}, "with": {},
	// Indonesian equivalents: the platform's own docs and users are bilingual.
	"yang": {}, "dan": {}, "di": {}, "ke": {}, "dari": {}, "untuk": {}, "pada": {},
	"apa": {}, "bagaimana": {}, "adalah": {}, "dengan": {},
}

// queryTerms tokenizes a query into lowercase alphanumeric terms for the
// lexical pass. Stripping to alphanumeric runs also makes the terms safe to
// hand to to_tsquery — no operator character can survive tokenization, so the
// query string can never carry tsquery syntax of the caller's choosing.
func queryTerms(q string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, tok := range tokenize(q) {
		if len(tok) < 2 {
			continue
		}
		if _, stop := stopwords[tok]; stop {
			continue
		}
		if _, dup := seen[tok]; dup {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
		if len(out) >= 16 {
			break
		}
	}
	return out
}

// tokenize splits text into lowercase alphanumeric runs.
func tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// termOverlap scores a chunk as the fraction of query terms it contains. Term
// presence is checked on TOKENS, not substrings, so "part" does not match
// "partition" and inflate the score.
func termOverlap(terms []string, content string) float64 {
	if len(terms) == 0 {
		return 0
	}
	have := map[string]struct{}{}
	for _, t := range tokenize(content) {
		have[t] = struct{}{}
	}
	hits := 0
	for _, t := range terms {
		if _, ok := have[t]; ok {
			hits++
		}
	}
	return float64(hits) / float64(len(terms))
}
