package connector

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the connector routes. Registered directly (not under a
// shared r.Route block) per §6.3 so the prefix can coexist with other modules.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/connectors", h.create)
	r.Get("/connectors", h.list)
	r.Get("/connectors/{id}", h.get)
	r.Patch("/connectors/{id}", h.update)
	r.Delete("/connectors/{id}", h.delete)

	r.Post("/connectors/{id}/sync", h.sync)
	r.Get("/connectors/{id}/syncs", h.listSyncs)
	r.Get("/connectors/{id}/syncs/{syncID}", h.getSync)
}

type handlers struct {
	svc *Service
}

type pageMeta struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type connectorResponse struct {
	Data *Connector `json:"data"`
}

type connectorListResponse struct {
	Data []*Connector `json:"data"`
	Page pageMeta     `json:"page"`
}

type syncResponse struct {
	Data *Sync `json:"data"`
}

type syncListResponse struct {
	Data []*Sync  `json:"data"`
	Page pageMeta `json:"page"`
}

// connectorRequest is the create/update body. The secret is write-only: it is
// accepted here but never echoed back (Connector has no secret field), and on
// update a nil secret keeps the stored one.
type connectorRequest struct {
	WorkspaceID   uuid.UUID         `json:"workspace_id"`
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Type          Type              `json:"type"`
	Config        SourceConfig      `json:"config"`
	SchemaMapping map[string]string `json:"schema_mapping,omitempty"`
	Secret        *Credential       `json:"secret,omitempty"`
	// SecretID references a central secret store (P-148) entry; takes
	// priority over Secret when both are present.
	SecretID                *uuid.UUID `json:"secret_id,omitempty"`
	DatasetName             string     `json:"dataset_name,omitempty"`
	Enabled                 bool       `json:"enabled,omitempty"`
	ScheduleIntervalSeconds *int64     `json:"schedule_interval_seconds,omitempty"`
}

func (req connectorRequest) toInput() UpsertInput {
	return UpsertInput{
		WorkspaceID:             req.WorkspaceID,
		Name:                    req.Name,
		Description:             req.Description,
		Type:                    req.Type,
		Config:                  req.Config,
		SchemaMapping:           req.SchemaMapping,
		Secret:                  req.Secret,
		SecretID:                req.SecretID,
		DatasetName:             req.DatasetName,
		Enabled:                 req.Enabled,
		ScheduleIntervalSeconds: req.ScheduleIntervalSeconds,
	}
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var req connectorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	in := req.toInput()
	in.CreatedBy = principalID(r)
	c, err := h.svc.Create(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, connectorResponse{Data: c})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wsID, err := uuid.Parse(q.Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid or missing workspace_id query parameter")
		return
	}
	p := ListParams{WorkspaceID: wsID}
	p.Page, _ = strconv.Atoi(q.Get("page"))
	p.PageSize, _ = strconv.Atoi(q.Get("page_size"))
	cs, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		writeError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, connectorListResponse{
		Data: cs,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	c, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, connectorResponse{Data: c})
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req connectorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	c, err := h.svc.Update(r.Context(), id, req.toInput(), principalID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, connectorResponse{Data: c})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sync starts a manual ingest run. It answers 202 with the sync record: the
// pull runs in the background and the caller polls the sync for progress
// (docs/22: long-running operations return 202 + a status resource).
func (h *handlers) sync(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	s, err := h.svc.Sync(r.Context(), id, SyncTriggerManual, principalID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, syncResponse{Data: s})
}

func (h *handlers) listSyncs(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	p := SyncListParams{ConnectorID: id}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	ss, total, err := h.svc.ListSyncs(r.Context(), p)
	if err != nil {
		writeError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, syncListResponse{
		Data: ss,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) getSync(w http.ResponseWriter, r *http.Request) {
	syncID, err := uuid.Parse(chi.URLParam(r, "syncID"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid syncID: must be a UUID")
		return
	}
	s, err := h.svc.GetSync(r.Context(), syncID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, syncResponse{Data: s})
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid id: must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

func principalID(r *http.Request) *uuid.UUID {
	p := httpserver.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(p.UserID)
	if err != nil {
		return nil
	}
	return &id
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	if stderrors.Is(err, ErrUnavailable) {
		httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeInternal,
			"connectors are not configured")
		return
	}
	httpserver.WriteDomainError(w, r, err)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func totalPages(total, pageSize int) int {
	if pageSize <= 0 || total <= 0 {
		return 0
	}
	return (total + pageSize - 1) / pageSize
}
