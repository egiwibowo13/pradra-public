package dataset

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

// MountRoutes registers the dataset HTTP routes on the given chi router. The
// router is expected to be the /api/v1 group. Routes are registered directly
// (not via r.Route) so other modules can safely add /datasets/{id}/* sub-routes.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/datasets", h.upload)
	r.Get("/datasets", h.list)
	r.Get("/datasets/{id}", h.get)
	r.Delete("/datasets/{id}", h.delete)
	r.Get("/datasets/{id}/download", h.download)
	r.Post("/datasets/{id}/validate", h.validate)
	r.Get("/datasets/{id}/stats", h.stats)
	r.Get("/datasets/{id}/validation", h.validation)
	r.Post("/datasets/{id}/versions", h.createVersion)
	r.Get("/datasets/{id}/versions", h.listVersions)
	r.Get("/datasets/{id}/versions/{versionID}", h.getVersion)
}

type handlers struct {
	svc *Service
}

type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type listResponse struct {
	Data []*Dataset `json:"data"`
	Page Page       `json:"page"`
}

type singleResponse struct {
	Data *Dataset `json:"data"`
}

type statsResponse struct {
	Data *Dataset `json:"data"`
}

type validationResponse struct {
	Data *Dataset `json:"data"`
}

type versionResponse struct {
	Data *Version `json:"data"`
}

type versionListResponse struct {
	Data []*Version `json:"data"`
	Page Page       `json:"page"`
}

func (h *handlers) upload(w http.ResponseWriter, r *http.Request) {
	// Enforce the dataset-specific upload limit on the raw body.
	r.Body = http.MaxBytesReader(w, r.Body, h.svc.MaxUploadBytes())

	// Parse multipart form: fields "name", "description"(opt), "workspace_id",
	// "source"(opt, default upload), and a file part "file".
	// Use a 32 KiB buffer for in-memory parts; the file is streamed.
	if err := r.ParseMultipartForm(32 << 10); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid multipart upload: "+err.Error())
		return
	}
	wsID, err := uuid.Parse(r.FormValue("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid or missing workspace_id")
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"name is required")
		return
	}
	description := r.FormValue("description")
	source := Source(r.FormValue("source"))
	if source == "" {
		source = SourceUpload
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"file part is required")
		return
	}
	defer file.Close()

	format := inferFormat(header.Filename)
	in := UploadInput{
		WorkspaceID: wsID,
		Name:        name,
		Description: description,
		Source:      source,
		Format:      format,
		SizeBytes:   header.Size,
	}
	d, err := h.svc.Upload(r.Context(), in, header.Filename, file)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	// P-031: upload triggers validation automatically so the dataset is profiled
	// and its status transitions to validated/failed without a separate call.
	// Validation failure does not undo the upload; the report is stored and the
	// record is returned with status=failed so the caller can fix and re-upload.
	if v, err := h.svc.Validate(r.Context(), d.ID); err == nil {
		d = v
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: d})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wsID, err := uuid.Parse(q.Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid or missing workspace_id query parameter")
		return
	}
	p := ListParams{
		WorkspaceID: wsID,
		Page:        atoiOrDefault(q.Get("page"), 1),
		PageSize:    atoiOrDefault(q.Get("page_size"), 20),
		Status:      Status(q.Get("status")),
	}
	datasets, total, err := h.svc.List(r.Context(), p)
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
		Data: datasets,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	d, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: d})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) download(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	rc, d, err := h.svc.Download(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+d.Name+".csv\"")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, rc); err != nil {
		// Connection likely broken; nothing useful to write at this point.
		return
	}
}

func (h *handlers) validate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	d, err := h.svc.Validate(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: d})
}

func (h *handlers) stats(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	d, err := h.svc.GetStats(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, statsResponse{Data: d})
}

func (h *handlers) validation(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	d, err := h.svc.GetValidation(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, validationResponse{Data: d})
}

func (h *handlers) createVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	v, err := h.svc.CreateVersion(r.Context(), CreateVersionInput{DatasetID: id})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, versionResponse{Data: v})
}

func (h *handlers) listVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p := VersionListParams{
		DatasetID: id,
		Page:      atoiOrDefault(q.Get("page"), 1),
		PageSize:  atoiOrDefault(q.Get("page_size"), 20),
	}
	vs, total, err := h.svc.ListVersions(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + p.PageSize - 1) / p.PageSize
	}
	writeJSON(w, http.StatusOK, versionListResponse{
		Data: vs,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) getVersion(w http.ResponseWriter, r *http.Request) {
	versionID, err := uuid.Parse(chi.URLParam(r, "versionID"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid versionID: must be a UUID")
		return
	}
	v, err := h.svc.GetVersion(r.Context(), versionID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, versionResponse{Data: v})
}

// inferFormat maps a filename extension to a dataset format tag.
func inferFormat(filename string) string {
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".csv"):
		return "csv"
	case strings.HasSuffix(lower, ".json"):
		return "json"
	case strings.HasSuffix(lower, ".parquet"):
		return "parquet"
	case strings.HasSuffix(lower, ".xlsx"):
		return "xlsx"
	default:
		return "csv"
	}
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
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
