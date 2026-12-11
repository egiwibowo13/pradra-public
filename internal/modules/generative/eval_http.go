package generative

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountEvalRoutes registers the generative evaluation routes (P-142) under a
// capability. Registered directly (not under a shared r.Route block) per §6.3.
func MountEvalRoutes(r chi.Router, svc *EvalService) {
	h := &evalHandlers{svc: svc}
	r.Post("/capabilities/{id}/golden-sets", h.createGoldenSet)
	r.Get("/capabilities/{id}/golden-sets", h.listGoldenSets)
	r.Get("/capabilities/{id}/golden-sets/active", h.activeGoldenSet)
	r.Post("/capabilities/{id}/golden-sets/{version}/activate", h.activateGoldenSet)

	r.Get("/capabilities/{id}/eval-config", h.getConfig)
	r.Put("/capabilities/{id}/eval-config", h.upsertConfig)

	r.Post("/capabilities/{id}/evaluations", h.runEval)
	r.Get("/capabilities/{id}/evaluations", h.listRuns)
	r.Get("/capabilities/{id}/evaluations/{run_id}", h.getRun)
	r.Get("/capabilities/{id}/eval-gate", h.gate)
}

type evalHandlers struct {
	svc *EvalService
}

type goldenSetResponse struct {
	Data *GoldenSet `json:"data"`
}

type goldenSetListResponse struct {
	Data []*GoldenSet `json:"data"`
}

type evalConfigResponse struct {
	Data *EvalConfig `json:"data"`
}

type evalRunResponse struct {
	Data *EvalRun `json:"data"`
}

type evalRunListResponse struct {
	Data []*EvalRun `json:"data"`
	Page pageMeta   `json:"page"`
}

type gateResponse struct {
	Data any `json:"data"`
}

// createGoldenSetRequest is the create-golden-set body.
type createGoldenSetRequest struct {
	Description string          `json:"description,omitempty"`
	Examples    []goldenExample `json:"examples"`
	Activate    bool            `json:"activate,omitempty"`
}

type goldenExample struct {
	Inputs    map[string]any `json:"inputs"`
	Reference map[string]any `json:"reference"`
}

func (h *evalHandlers) createGoldenSet(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	var req createGoldenSetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	examples := make([]GoldenExample, 0, len(req.Examples))
	for _, e := range req.Examples {
		examples = append(examples, GoldenExample{Inputs: e.Inputs, Reference: e.Reference})
	}
	gs, err := h.svc.CreateGoldenSet(r.Context(), CreateGoldenSetInput{
		CapabilityID: capID,
		Description:  req.Description,
		Examples:     examples,
		Activate:     req.Activate,
		CreatedBy:    principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, goldenSetResponse{Data: gs})
}

func (h *evalHandlers) listGoldenSets(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	sets, err := h.svc.ListGoldenSets(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, goldenSetListResponse{Data: sets})
}

func (h *evalHandlers) activeGoldenSet(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	gs, err := h.svc.GetActiveGoldenSet(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, goldenSetResponse{Data: gs})
}

func (h *evalHandlers) activateGoldenSet(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	gs, err := h.svc.ActivateGoldenSet(r.Context(), capID, version)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, goldenSetResponse{Data: gs})
}

// upsertConfigRequest is the eval-config body. A blank/absent judge_adapter_id
// disables the judge.
type upsertConfigRequest struct {
	JudgeAdapterID *string       `json:"judge_adapter_id,omitempty"`
	Rubric         string        `json:"rubric,omitempty"`
	ContentFilter  ContentFilter `json:"content_filter"`
}

func (h *evalHandlers) getConfig(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	c, err := h.svc.GetEvalConfig(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, evalConfigResponse{Data: c})
}

func (h *evalHandlers) upsertConfig(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	var req upsertConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	var judgeID *uuid.UUID
	if req.JudgeAdapterID != nil && *req.JudgeAdapterID != "" {
		id, err := uuid.Parse(*req.JudgeAdapterID)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid judge_adapter_id: must be a UUID")
			return
		}
		judgeID = &id
	}
	c, err := h.svc.UpsertEvalConfig(r.Context(), UpsertEvalConfigInput{
		CapabilityID:   capID,
		JudgeAdapterID: judgeID,
		Rubric:         req.Rubric,
		ContentFilter:  req.ContentFilter,
		UpdatedBy:      principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, evalConfigResponse{Data: c})
}

// runEvalRequest optionally pins the prompt version to evaluate; 0/absent means
// the active version.
type runEvalRequest struct {
	PromptVersion int `json:"prompt_version,omitempty"`
}

func (h *evalHandlers) runEval(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	var req runEvalRequest
	// An empty body is valid (evaluate the active version).
	_ = json.NewDecoder(r.Body).Decode(&req)
	run, err := h.svc.Run(r.Context(), RunEvalInput{CapabilityID: capID, PromptVersion: req.PromptVersion})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, evalRunResponse{Data: run})
}

func (h *evalHandlers) listRuns(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	p := EvalListParams{CapabilityID: capID}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	runs, total, err := h.svc.ListRuns(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, evalRunListResponse{
		Data: runs,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *evalHandlers) getRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := parseID(w, r); !ok {
		return
	}
	runID, err := uuid.Parse(chi.URLParam(r, "run_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid run id: must be a UUID")
		return
	}
	run, err := h.svc.GetRun(r.Context(), runID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, evalRunResponse{Data: run})
}

// gate returns the current acceptance-gate result for a prompt version, so a UI
// can show whether activation would be allowed before attempting it.
func (h *evalHandlers) gate(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	version, _ := strconv.Atoi(r.URL.Query().Get("prompt_version"))
	check, err := h.svc.Gate(r.Context(), capID, version)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, gateResponse{Data: check})
}
