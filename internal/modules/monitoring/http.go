package monitoring

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the monitoring HTTP routes on the given chi router.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Get("/deployments/{id}/metrics", h.metrics)
	r.Get("/deployments/{id}/alerts", h.alerts)
	r.Get("/monitoring/alerts", h.allAlerts)
}

type handlers struct {
	svc *Service
}

type metricsResponse struct {
	Data *DeploymentMetrics `json:"data"`
}

type alertListResponse struct {
	Data []Alert `json:"data"`
}

func (h *handlers) metrics(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeploymentID(w, r)
	if !ok {
		return
	}
	window := defaultWindow
	if v := r.URL.Query().Get("range"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid range: must be a positive duration like 1h")
			return
		}
		window = d
	}
	m, err := h.svc.Metrics(r.Context(), id, window)
	if err != nil {
		writeMonitoringError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, metricsResponse{Data: m})
}

func (h *handlers) alerts(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeploymentID(w, r)
	if !ok {
		return
	}
	alerts, err := h.svc.Alerts(r.Context(), id)
	if err != nil {
		writeMonitoringError(w, r, err)
		return
	}
	if alerts == nil {
		alerts = []Alert{}
	}
	writeJSON(w, http.StatusOK, alertListResponse{Data: alerts})
}

func (h *handlers) allAlerts(w http.ResponseWriter, r *http.Request) {
	alerts, err := h.svc.AllAlerts(r.Context())
	if err != nil {
		writeMonitoringError(w, r, err)
		return
	}
	if alerts == nil {
		alerts = []Alert{}
	}
	writeJSON(w, http.StatusOK, alertListResponse{Data: alerts})
}

// parseDeploymentID validates the path id is a UUID before it is ever
// interpolated into a PromQL/Alertmanager filter string — reject malformed
// input at the boundary (docs/25) rather than relying on query-string
// escaping alone.
func parseDeploymentID(w http.ResponseWriter, r *http.Request) (string, bool) {
	raw := chi.URLParam(r, "id")
	id, err := uuid.Parse(raw)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return "", false
	}
	return id.String(), true
}

func writeMonitoringError(w http.ResponseWriter, r *http.Request, err error) {
	if stderrors.Is(err, ErrMonitoringUnavailable) {
		httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeMonitoringUnavailable,
			"monitoring backend is not configured")
		return
	}
	httpserver.WriteError(w, r, http.StatusBadGateway, httpserver.CodeInternal, "monitoring query failed")
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
