package knowledge

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

const (
	// maxInlineIngestBytes bounds a JSON {"content": "..."} body. Inline text is
	// pasted or generated, so it is small; a body this size is already a sign
	// the caller should be uploading a file.
	maxInlineIngestBytes = 8 << 20 // 8 MiB
	// maxFileIngestBytes bounds a multipart upload. It is deliberately larger
	// than the inline limit: the old 32 MiB was chosen for text, and a binary
	// format carries fonts, images and structure that text does not — a 90-page
	// PDF manual routinely exceeds what its extracted text weighs.
	maxFileIngestBytes = 64 << 20 // 64 MiB
)

// MountRoutes registers the knowledge (RAG) HTTP routes on the /api/v1 group.
// Routes are registered directly (not via r.Route) so the /capabilities prefix
// shared with other modules does not panic chi (§6.3).
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/knowledge-sources", h.create)
	r.Get("/knowledge-sources", h.list)
	r.Get("/knowledge-sources/{id}", h.get)
	r.Delete("/knowledge-sources/{id}", h.delete)
	r.Post("/knowledge-sources/{id}/ingest", h.ingest)
	r.Post("/knowledge-sources/{id}/acknowledge", h.acknowledge)
	r.Post("/knowledge-sources/{id}/search", h.search)

	r.Post("/capabilities/{id}/retrieval", h.bind)
	r.Get("/capabilities/{id}/retrieval", h.getConfig)
	r.Delete("/capabilities/{id}/retrieval", h.unbind)
}

type handlers struct {
	svc *Service
}

type sourceResponse struct {
	Data *Source `json:"data"`
}

type configResponse struct {
	Data *RetrievalConfig `json:"data"`
}

type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type listResponse struct {
	Data []*Source `json:"data"`
	Page Page      `json:"page"`
}

type createRequest struct {
	WorkspaceID    string `json:"workspace_id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	AdapterID      string `json:"adapter_id"`
	EmbeddingModel string `json:"embedding_model"`
	ChunkSize      int    `json:"chunk_size"`
	ChunkOverlap   int    `json:"chunk_overlap"`
	PIIScanEnabled bool   `json:"pii_scan_enabled"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	// The principal carries no organization (neither a JWT access token nor an
	// API token has one), so an empty value here is normal, not an error: the
	// service resolves the org from the workspace. Failing the request on it
	// made source creation impossible for every caller.
	orgID := principalOrg(r)
	wsID, err := uuid.Parse(strings.TrimSpace(req.WorkspaceID))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid or missing workspace_id")
		return
	}
	adapterID, err := uuid.Parse(strings.TrimSpace(req.AdapterID))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid or missing adapter_id")
		return
	}
	in := CreateSourceInput{
		OrgID:          orgID,
		WorkspaceID:    wsID,
		Name:           req.Name,
		Description:    req.Description,
		AdapterID:      adapterID,
		EmbeddingModel: req.EmbeddingModel,
		ChunkSize:      req.ChunkSize,
		ChunkOverlap:   req.ChunkOverlap,
		PIIScanEnabled: req.PIIScanEnabled,
		CreatedBy:      principalID(r),
	}
	src, err := h.svc.CreateSource(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, sourceResponse{Data: src})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wsID, err := uuid.Parse(q.Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid or missing workspace_id query parameter")
		return
	}
	p := ListParams{
		WorkspaceID: wsID,
		Page:        atoiOrDefault(q.Get("page"), 1),
		PageSize:    atoiOrDefault(q.Get("page_size"), 20),
	}
	sources, total, err := h.svc.ListSources(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + p.PageSize - 1) / p.PageSize
	}
	writeJSON(w, http.StatusOK, listResponse{
		Data: sources,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	src, err := h.svc.GetSource(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sourceResponse{Data: src})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteSource(r.Context(), id); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ingest starts an async ingest and returns 202. Content arrives either as a
// multipart file part "file" or a JSON body {"content": "..."}.
func (h *handlers) ingest(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	in, ok := readIngestContent(w, r)
	if !ok {
		return
	}
	in.SourceID = id
	src, err := h.svc.Ingest(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	// Long-running op: 202 + the source whose status the caller polls to terminal.
	writeJSON(w, http.StatusAccepted, sourceResponse{Data: src})
}

func (h *handlers) acknowledge(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	src, err := h.svc.Acknowledge(r.Context(), id, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sourceResponse{Data: src})
}

type searchRequest struct {
	Query         string  `json:"query"`
	SourceVersion int     `json:"source_version"`
	Mode          string  `json:"mode"`
	TopK          int     `json:"top_k"`
	MinScore      float64 `json:"min_score"`
	Hybrid        *bool   `json:"hybrid"`
	ContextWindow *int    `json:"context_window"`
}

type searchResponse struct {
	Data []SearchHit `json:"data"`
	Meta SearchMeta  `json:"meta"`
}

func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req searchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in := SearchInput{
		SourceID:      id,
		SourceVersion: req.SourceVersion,
		Query:         req.Query,
		Mode:          SearchMode(strings.TrimSpace(req.Mode)),
		TopK:          req.TopK,
		MinScore:      req.MinScore,
		// The HTTP surface is new in P-203, so hybrid + a context window are the
		// defaults here; only the pre-existing capability binding defaults off.
		Hybrid:        true,
		ContextWindow: -1,
	}
	if req.Hybrid != nil {
		in.Hybrid = *req.Hybrid
	}
	if req.ContextWindow != nil {
		in.ContextWindow = *req.ContextWindow
	}
	hits, meta, err := h.svc.SearchHits(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, searchResponse{Data: hits, Meta: meta})
}

type bindRequest struct {
	SourceID      string  `json:"source_id"`
	SourceVersion int     `json:"source_version"`
	WorkspaceID   string  `json:"workspace_id"`
	TopK          int     `json:"top_k"`
	MinScore      float64 `json:"min_score"`
	Hybrid        bool    `json:"hybrid"`
	ContextWindow int     `json:"context_window"`
}

func (h *handlers) bind(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	var req bindRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	sourceID, err := uuid.Parse(strings.TrimSpace(req.SourceID))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid or missing source_id")
		return
	}
	var wsID uuid.UUID
	if s := strings.TrimSpace(req.WorkspaceID); s != "" {
		if wsID, err = uuid.Parse(s); err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid workspace_id")
			return
		}
	}
	cfg, err := h.svc.Bind(r.Context(), BindInput{
		CapabilityID:  capID,
		WorkspaceID:   wsID,
		SourceID:      sourceID,
		SourceVersion: req.SourceVersion,
		TopK:          req.TopK,
		MinScore:      req.MinScore,
		Hybrid:        req.Hybrid,
		ContextWindow: req.ContextWindow,
		CreatedBy:     principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, configResponse{Data: cfg})
}

func (h *handlers) getConfig(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	cfg, err := h.svc.GetConfig(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, configResponse{Data: cfg})
}

func (h *handlers) unbind(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Unbind(r.Context(), capID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── helpers ──────────────────────────────────────────────────────────────────

// readIngestContent reads either a multipart file part or a JSON body. A file
// is handed on as BYTES with its filename, never decoded to a string here: the
// format decision (and the refusal of an unsupported one) belongs to the
// service, which sees the bytes and the name together.
func readIngestContent(w http.ResponseWriter, r *http.Request) (IngestInput, bool) {
	if isMultipart(r.Header.Get("Content-Type")) {
		r.Body = http.MaxBytesReader(w, r.Body, maxFileIngestBytes)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid multipart upload: "+err.Error())
			return IngestInput{}, false
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "file part is required")
			return IngestInput{}, false
		}
		defer file.Close()
		b, err := io.ReadAll(file)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "could not read file")
			return IngestInput{}, false
		}
		name := ""
		if header != nil {
			name = header.Filename
		}
		return IngestInput{File: b, Filename: name}, true
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxInlineIngestBytes)
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body: "+err.Error())
		return IngestInput{}, false
	}
	return IngestInput{Content: body.Content}, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid id")
		return uuid.UUID{}, false
	}
	return id, true
}

// principalOrg returns the caller's organization when the principal carries one,
// and the zero UUID otherwise — the caller resolves it from the workspace.
func principalOrg(r *http.Request) uuid.UUID {
	p := httpserver.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(p.OrgID)
	if err != nil {
		return uuid.UUID{}
	}
	return id
}

func principalID(r *http.Request) *uuid.UUID {
	p := httpserver.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(p.UserID)
	if err != nil {
		return nil
	}
	return &id
}

func isMultipart(ct string) bool {
	return strings.HasPrefix(ct, "multipart/form-data")
}

func atoiOrDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
