package audit

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the authenticated audit query route. The router is
// expected to be the protected /api/v1 subgroup. authz enforces the
// admin:platform permission; nil disables enforcement (tests).
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}
	r.With(httpserver.RequirePermission(authz, "admin", "platform", nil)).
		Get("/audit", h.list)
}

type handlers struct {
	svc *Service
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := ListParams{
		Action:       q.Get("action"),
		ResourceType: q.Get("resource_type"),
		Page:         atoiOrDefault(q.Get("page"), 1),
		PageSize:     atoiOrDefault(q.Get("page_size"), 50),
	}
	if s := q.Get("actor_id"); s != "" {
		if id, err := uuid.Parse(s); err == nil {
			p.ActorID = &id
		}
	}
	if s := q.Get("resource_id"); s != "" {
		if id, err := uuid.Parse(s); err == nil {
			p.ResourceID = &id
		}
	}
	if s := q.Get("from"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			p.From = &t
		}
	}
	if s := q.Get("to"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			p.To = &t
		}
	}
	logs, total, err := h.svc.List(r.Context(), p)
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
		Data: logs,
		Page: page{
			Number:     p.Page,
			Size:       p.PageSize,
			TotalPages: pages,
			TotalItems: total,
		},
	})
}

type page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type listResponse struct {
	Data []*AuditLog `json:"data"`
	Page page        `json:"page"`
}

func atoiOrDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return def
	}
	return n
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
