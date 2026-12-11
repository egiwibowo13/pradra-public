package knowledge

import (
	"context"
	"strconv"

	"github.com/google/uuid"
)

// SearchHit is one retrieved chunk as an API/tool result: the text, where it
// came from, and a citation a consumer can render without inventing a locator.
type SearchHit struct {
	ChunkID       uuid.UUID `json:"chunk_id"`
	SourceID      uuid.UUID `json:"source_id"`
	SourceVersion int       `json:"source_version"`
	Ordinal       int       `json:"ordinal"`
	// Page is omitted for an unpaginated document rather than sent as 0 — a
	// consumer must not be able to render "page 0".
	Page int `json:"page,omitempty"`
	// Citation is the ready-made `[Title - Page N]` prefix, so every consumer
	// cites a document the same way instead of each formatting its own.
	Citation string    `json:"citation"`
	URL      string    `json:"url,omitempty"`
	Score    float64   `json:"score"`
	Match    MatchKind `json:"match"`
	Content  string    `json:"content"`
}

// SearchMeta describes the search that produced the hits.
type SearchMeta struct {
	SourceID      uuid.UUID  `json:"source_id"`
	SourceVersion int        `json:"source_version"`
	Title         string     `json:"title"`
	Mode          SearchMode `json:"mode"`
	Returned      int        `json:"returned"`
	// WithheldForInjection is reported, never hidden: a consumer that sees 0
	// hits and no notice would conclude the document is silent on the question.
	WithheldForInjection int `json:"withheld_for_injection"`
}

// SearchHits runs a search and renders it as API results with citations and
// (when the original file is stored) a link.
func (s *Service) SearchHits(ctx context.Context, in SearchInput) ([]SearchHit, SearchMeta, error) {
	res, err := s.Search(ctx, in)
	if err != nil {
		return nil, SearchMeta{}, err
	}
	mode := in.Mode
	if !mode.Valid() {
		mode = SearchNormal
	}
	meta := SearchMeta{
		SourceID:             res.Source.ID,
		SourceVersion:        in.SourceVersion,
		Title:                sourceTitle(res.Source),
		Mode:                 mode,
		Returned:             len(res.Chunks),
		WithheldForInjection: res.WithheldForInjection,
	}
	if meta.SourceVersion <= 0 {
		meta.SourceVersion = res.Source.Version
	}
	// One presigned link per search, not per chunk: every chunk of a source
	// points at the same file, and presigning per chunk would be N identical
	// signatures. A failure here degrades the citation link; it never fails the
	// search, because the answer is still fully supported by the text.
	url := ""
	if s.store != nil && res.Source.StorageKey != "" && len(res.Chunks) > 0 {
		if u, err := s.store.PresignGet(ctx, res.Source.StorageKey, s.rag.CitationTTL); err != nil {
			s.log.Warn("knowledge: presign citation link", "source_id", res.Source.ID, "err", err)
		} else {
			url = u
		}
	}
	hits := make([]SearchHit, 0, len(res.Chunks))
	for _, sc := range res.Chunks {
		hits = append(hits, SearchHit{
			ChunkID:       sc.Chunk.ID,
			SourceID:      sc.Chunk.SourceID,
			SourceVersion: sc.Chunk.SourceVersion,
			Ordinal:       sc.Chunk.Ordinal,
			Page:          sc.Chunk.PageNumber,
			Citation:      hitCitation(res.Source, sc.Chunk),
			URL:           url,
			Score:         sc.Score,
			Match:         sc.Kind,
			Content:       sc.Chunk.Content,
		})
	}
	return hits, meta, nil
}

// SearchDocuments is the agent-tool entry point (agenttool's DocumentSearcher):
// one tool is bound to ONE source, so the scope is a property of the tool
// configuration and never a model-supplied filter the model could guess wrong.
//
// workspaceID is the agent run's workspace. A source outside it answers
// not-found — the tenant boundary is checked here, on every call, not assumed
// from the grant.
func (s *Service) SearchDocuments(ctx context.Context, workspaceID, sourceID uuid.UUID, sourceVersion int, query string, mode string) (map[string]any, error) {
	hits, meta, err := s.SearchHits(ctx, SearchInput{
		SourceID:      sourceID,
		SourceVersion: sourceVersion,
		WorkspaceID:   workspaceID,
		Query:         query,
		Mode:          SearchMode(mode),
		Hybrid:        true,
		ContextWindow: -1,
	})
	if err != nil {
		return nil, err
	}
	results := make([]map[string]any, 0, len(hits))
	for _, h := range hits {
		row := map[string]any{
			"citation": h.Citation,
			"content":  h.Content,
			"score":    h.Score,
		}
		if h.Page > 0 {
			row["page"] = h.Page
		}
		if h.URL != "" {
			row["url"] = h.URL
		}
		results = append(results, row)
	}
	out := map[string]any{
		"document": meta.Title,
		"results":  results,
	}
	if len(results) == 0 {
		// Explicitly say nothing was found, in this ONE document. Widening the
		// search to the rest of the corpus would answer with someone else's
		// document while claiming it is theirs — silence is the correct answer.
		out["note"] = "no passage in " + meta.Title + " matches this query"
	}
	if meta.WithheldForInjection > 0 {
		out["withheld_for_injection"] = meta.WithheldForInjection
		out["note"] = "some passages were withheld because they contained instruction-like text"
	}
	return out, nil
}

func sourceTitle(src *Source) string {
	if src == nil {
		return ""
	}
	if src.OriginalFilename != "" {
		return src.OriginalFilename
	}
	return src.Name
}

// hitCitation always renders a citation for an API/tool consumer, including for
// an inline-text source: unlike the generative context block, this surface is
// new in P-203, so there is no earlier output shape to preserve.
func hitCitation(src *Source, c Chunk) string {
	title := sourceTitle(src)
	if title == "" {
		return ""
	}
	if c.PageNumber > 0 {
		return "[" + title + " - Page " + strconv.Itoa(c.PageNumber) + "]"
	}
	return "[" + title + "]"
}
