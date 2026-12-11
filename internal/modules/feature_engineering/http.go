package feature_engineering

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

// MountRoutes registers the feature set HTTP routes on the given chi router.
// The router is expected to be the /api/v1 group. Routes are registered
// directly (not via r.Route) so they coexist with the dataset module's
// /datasets/{id} routes.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/datasets/{id}/feature-sets", h.create)
	r.Get("/datasets/{id}/feature-sets", h.list)
	r.Get("/datasets/{id}/feature-sets/{featureSetID}", h.get)
	r.Patch("/datasets/{id}/feature-sets/{featureSetID}", h.update)
	r.Delete("/datasets/{id}/feature-sets/{featureSetID}", h.delete)
	r.Post("/datasets/{id}/feature-sets/{featureSetID}/preview", h.preview)
	r.Post("/datasets/{id}/feature-sets/{featureSetID}/versions", h.createVersion)
	r.Get("/datasets/{id}/feature-sets/{featureSetID}/versions", h.listVersions)
	r.Get("/datasets/{id}/feature-sets/{featureSetID}/versions/{fsVersionID}", h.getVersion)
	r.Get("/datasets/{id}/feature-sets/{featureSetID}/versions/{fsVersionID}/download", h.downloadVersion)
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
	Data []*FeatureSet `json:"data"`
	Page Page          `json:"page"`
}

type singleResponse struct {
	Data *FeatureSet `json:"data"`
}

type previewResponse struct {
	Data *PreviewResult `json:"data"`
}

type featureRequest struct {
	Column    string `json:"column"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Encoding  string `json:"encoding"`
	Scaling   string `json:"scaling"`
	Nullable  bool   `json:"nullable"`
	FillValue string `json:"fill_value"`
	Transform string `json:"transform"`
}

type createRequest struct {
	DatasetVersionID string           `json:"dataset_version_id"`
	Name             string           `json:"name"`
	Description      string           `json:"description,omitempty"`
	Features         []featureRequest `json:"features,omitempty"`
	TargetColumn     string           `json:"target_column,omitempty"`
	ProblemType      string           `json:"problem_type,omitempty"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	datasetID, ok := parseDatasetID(w, r)
	if !ok {
		return
	}
	var req createRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	versionID, err := uuid.Parse(req.DatasetVersionID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid dataset_version_id: must be a UUID")
		return
	}
	fs, err := h.svc.Create(r.Context(), CreateInput{
		DatasetID:        datasetID,
		DatasetVersionID: versionID,
		Name:             req.Name,
		Description:      req.Description,
		Features:         toFeatures(req.Features),
		TargetColumn:     req.TargetColumn,
		ProblemType:      ProblemType(req.ProblemType),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: fs})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	datasetID, ok := parseDatasetID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p := ListParams{
		DatasetID: datasetID,
		Page:      atoiOrDefault(q.Get("page"), 1),
		PageSize:  atoiOrDefault(q.Get("page_size"), 20),
	}
	if dv := q.Get("dataset_version_id"); dv != "" {
		vid, err := uuid.Parse(dv)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid dataset_version_id query parameter")
			return
		}
		p.DatasetVersionID = vid
	}
	fss, total, err := h.svc.List(r.Context(), p)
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
		Data: fss,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	fsID, ok := parseFeatureSetID(w, r)
	if !ok {
		return
	}
	fs, err := h.svc.Get(r.Context(), fsID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: fs})
}

type updateRequest struct {
	Name         *string           `json:"name,omitempty"`
	Description  *string           `json:"description,omitempty"`
	Features     *[]featureRequest `json:"features,omitempty"`
	TargetColumn *string           `json:"target_column,omitempty"`
	ProblemType  *string           `json:"problem_type,omitempty"`
	Status       *string           `json:"status,omitempty"`
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	fsID, ok := parseFeatureSetID(w, r)
	if !ok {
		return
	}
	var req updateRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	in := UpdateInput{
		Name:         req.Name,
		Description:  req.Description,
		TargetColumn: req.TargetColumn,
	}
	if req.Features != nil {
		feats := toFeatures(*req.Features)
		in.Features = &feats
	}
	if req.ProblemType != nil {
		pt := ProblemType(*req.ProblemType)
		in.ProblemType = &pt
	}
	if req.Status != nil {
		st := Status(*req.Status)
		in.Status = &st
	}
	fs, err := h.svc.Update(r.Context(), fsID, in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: fs})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	fsID, ok := parseFeatureSetID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), fsID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) preview(w http.ResponseWriter, r *http.Request) {
	fsID, ok := parseFeatureSetID(w, r)
	if !ok {
		return
	}
	res, err := h.svc.Preview(r.Context(), fsID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, previewResponse{Data: res})
}

func toFeatures(reqs []featureRequest) []Feature {
	out := make([]Feature, 0, len(reqs))
	for _, rq := range reqs {
		out = append(out, Feature{
			Column: rq.Column, Name: rq.Name, Role: rq.Role,
			Encoding: Encoding(rq.Encoding), Scaling: Scaling(rq.Scaling),
			Nullable: rq.Nullable, FillValue: rq.FillValue,
			Transform: strings.TrimSpace(rq.Transform),
		})
	}
	return out
}

type versionResponse struct {
	Data *FeatureSetVersion `json:"data"`
}

type versionListResponse struct {
	Data []*FeatureSetVersion `json:"data"`
	Page Page                 `json:"page"`
}

func (h *handlers) createVersion(w http.ResponseWriter, r *http.Request) {
	fsID, ok := parseFeatureSetID(w, r)
	if !ok {
		return
	}
	v, err := h.svc.CreateVersion(r.Context(), CreateVersionInput{FeatureSetID: fsID})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, versionResponse{Data: v})
}

func (h *handlers) listVersions(w http.ResponseWriter, r *http.Request) {
	fsID, ok := parseFeatureSetID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p := FeatureSetVersionListParams{
		FeatureSetID: fsID,
		Page:         atoiOrDefault(q.Get("page"), 1),
		PageSize:     atoiOrDefault(q.Get("page_size"), 20),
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
	vid, err := uuid.Parse(chi.URLParam(r, "fsVersionID"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid fsVersionID: must be a UUID")
		return
	}
	v, err := h.svc.GetVersion(r.Context(), vid)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, versionResponse{Data: v})
}

func (h *handlers) downloadVersion(w http.ResponseWriter, r *http.Request) {
	vid, err := uuid.Parse(chi.URLParam(r, "fsVersionID"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid fsVersionID: must be a UUID")
		return
	}
	rc, _, err := h.svc.DownloadVersion(r.Context(), vid)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="features.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func parseDatasetID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid dataset id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func parseFeatureSetID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "featureSetID"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid featureSetID: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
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
