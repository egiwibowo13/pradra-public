package toolworker

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers pool administration and the worker-facing endpoints.
//
// Auth is the platform's existing bearer credential — an API token (aif_…) or a
// JWT. There is deliberately NO separate worker credential: a new secret type
// would need its own issuance, rotation, revocation and audit story, and the
// API token already has all four.
//
// Direct registration per §6.3 (the /organizations prefix is shared).
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(req *http.Request) []uuid.UUID {
		id, err := uuid.Parse(chi.URLParam(req, "id"))
		if err != nil {
			return nil // fail secure: platform scope only
		}
		return []uuid.UUID{id}
	}
	manage := httpserver.RequirePermission(authz, "manage", "tool_worker", orgScope)

	// Administration.
	r.With(manage).Post("/organizations/{id}/tool-worker-pools", h.createPool)
	r.With(manage).Get("/organizations/{id}/tool-worker-pools", h.listPools)
	r.With(manage).Get("/organizations/{id}/tool-worker-pools/{poolID}", h.getPool)
	r.With(manage).Put("/organizations/{id}/tool-worker-pools/{poolID}", h.updatePool)
	r.With(manage).Delete("/organizations/{id}/tool-worker-pools/{poolID}", h.deletePool)
	r.With(manage).Get("/organizations/{id}/tool-worker-pools/{poolID}/workers", h.listWorkers)

	// Worker-facing. Same permission: connecting a worker publishes tool
	// definitions, which is an administrative act.
	r.With(manage).Post("/organizations/{id}/tool-worker-pools/{poolName}/register", h.register)
	r.With(manage).Post("/organizations/{id}/tool-worker-pools/{poolName}/claim", h.claim)
	r.With(manage).Post("/organizations/{id}/tool-jobs/{jobID}/result", h.result)
	r.With(manage).Post("/organizations/{id}/tool-jobs/{jobID}/heartbeat", h.heartbeat)
	r.With(manage).Get("/organizations/{id}/tool-jobs/{jobID}", h.getJob)
}

type handlers struct{ svc *Service }

// ── administration ───────────────────────────────────────────────────────────

type poolRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

func (h *handlers) createPool(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id", "organization")
	if !ok {
		return
	}
	var body poolRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	p, err := h.svc.CreatePool(r.Context(), PoolUpsertInput{
		OrgID:       orgID,
		Name:        body.Name,
		Description: body.Description,
		Status:      PoolStatus(body.Status),
		ActorID:     actorID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": p})
}

func (h *handlers) listPools(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id", "organization")
	if !ok {
		return
	}
	pools, err := h.svc.ListPools(r.Context(), orgID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	if pools == nil {
		pools = []*Pool{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": pools})
}

func (h *handlers) getPool(w http.ResponseWriter, r *http.Request) {
	p, ok := h.scopedPool(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": p})
}

func (h *handlers) updatePool(w http.ResponseWriter, r *http.Request) {
	p, ok := h.scopedPool(w, r)
	if !ok {
		return
	}
	var body poolRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	out, err := h.svc.UpdatePool(r.Context(), p.ID, PoolUpsertInput{
		Name:        body.Name,
		Description: body.Description,
		Status:      PoolStatus(body.Status),
		ActorID:     actorID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (h *handlers) deletePool(w http.ResponseWriter, r *http.Request) {
	p, ok := h.scopedPool(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeletePool(r.Context(), p.ID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) listWorkers(w http.ResponseWriter, r *http.Request) {
	p, ok := h.scopedPool(w, r)
	if !ok {
		return
	}
	workers, err := h.svc.ListWorkers(r.Context(), p.ID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	if workers == nil {
		workers = []*Worker{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": workers})
}

// ── worker-facing ────────────────────────────────────────────────────────────

type registerRequest struct {
	InstanceID string                   `json:"instance_id"`
	SDKVersion string                   `json:"sdk_version"`
	Tools      []agenttool.ManifestTool `json:"tools"`
	// Contexts are the app-context descriptors this product declares (P-206),
	// registered in the same handshake as the tools so code-first setup stays one
	// round trip.
	Contexts []descriptorRequest `json:"contexts,omitempty"`
}

// descriptorRequest is the wire shape of one app-context descriptor. The
// prefetch mapping is DECLARATIVE ({"order_id":"$context_id"}) because the
// prefetch runs on the server: a closure in the developer's process cannot be
// called from here.
type descriptorRequest struct {
	ContextType    string                  `json:"context_type"`
	Scope          string                  `json:"scope"`
	PinnedTools    []string                `json:"pinned_tools,omitempty"`
	PrefetchTool   string                  `json:"prefetch_tool,omitempty"`
	PrefetchArgs   map[string]any          `json:"prefetch_args,omitempty"`
	DigestFields   []agenttool.DigestField `json:"digest_fields,omitempty"`
	DigestMaxChars int                     `json:"digest_max_chars,omitempty"`
}

func (d descriptorRequest) toInput() agenttool.DescriptorInput {
	return agenttool.DescriptorInput{
		ContextType:    d.ContextType,
		Scope:          agenttool.ContextScope(d.Scope),
		PinnedTools:    d.PinnedTools,
		PrefetchTool:   d.PrefetchTool,
		PrefetchArgs:   d.PrefetchArgs,
		DigestFields:   d.DigestFields,
		DigestMaxChars: d.DigestMaxChars,
	}
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id", "organization")
	if !ok {
		return
	}
	var body registerRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	descriptors := make([]agenttool.DescriptorInput, 0, len(body.Contexts))
	for _, c := range body.Contexts {
		descriptors = append(descriptors, c.toInput())
	}
	out, err := h.svc.Register(r.Context(), RegisterInput{
		OrgID:       orgID,
		PoolName:    chi.URLParam(r, "poolName"),
		InstanceID:  body.InstanceID,
		SDKVersion:  body.SDKVersion,
		Tools:       body.Tools,
		Descriptors: descriptors,
		ActorID:     actorID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": out})
}

type claimRequest struct {
	InstanceID string `json:"instance_id"`
}

// claim long-polls. An empty queue answers 204 rather than an empty 200 body,
// so a worker's "nothing to do" is a status check, not a JSON parse.
func (h *handlers) claim(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id", "organization")
	if !ok {
		return
	}
	var body claimRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.InstanceID == "" {
		httpserver.WriteDomainError(w, r, domerr.NewWithDetails(domerr.CodeInvalidInput,
			"invalid claim", domerr.Detail{Field: "instance_id", Issue: "is required"}))
		return
	}
	job, err := h.svc.Claim(r.Context(), orgID, chi.URLParam(r, "poolName"), body.InstanceID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	if job == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": job})
}

type resultRequest struct {
	InstanceID string         `json:"instance_id"`
	Output     map[string]any `json:"output"`
	Error      string         `json:"error"`
}

func (h *handlers) result(w http.ResponseWriter, r *http.Request) {
	jobID, ok := h.scopedJob(w, r)
	if !ok {
		return
	}
	var body resultRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.Complete(r.Context(), jobID, body.InstanceID, body.Output, body.Error); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) heartbeat(w http.ResponseWriter, r *http.Request) {
	jobID, ok := h.scopedJob(w, r)
	if !ok {
		return
	}
	var body claimRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.Heartbeat(r.Context(), jobID, body.InstanceID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) getJob(w http.ResponseWriter, r *http.Request) {
	jobID, ok := h.scopedJob(w, r)
	if !ok {
		return
	}
	j, err := h.svc.GetJob(r.Context(), jobID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": j})
}

// ── helpers ──────────────────────────────────────────────────────────────────

// scopedPool resolves {poolID} and refuses one belonging to another org. The
// answer is not-found, never forbidden — confirming the row exists elsewhere
// would leak it (the pin/adapter convention).
func (h *handlers) scopedPool(w http.ResponseWriter, r *http.Request) (*Pool, bool) {
	orgID, ok := pathUUID(w, r, "id", "organization")
	if !ok {
		return nil, false
	}
	poolID, ok := pathUUID(w, r, "poolID", "tool worker pool")
	if !ok {
		return nil, false
	}
	p, err := h.svc.GetPool(r.Context(), poolID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return nil, false
	}
	if p.OrgID != orgID {
		httpserver.WriteDomainError(w, r, domerr.New(domerr.CodeNotFound, "tool worker pool not found"))
		return nil, false
	}
	return p, true
}

// scopedJob resolves {jobID} and refuses one whose pool belongs to another org.
func (h *handlers) scopedJob(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	orgID, ok := pathUUID(w, r, "id", "organization")
	if !ok {
		return uuid.UUID{}, false
	}
	jobID, ok := pathUUID(w, r, "jobID", "tool job")
	if !ok {
		return uuid.UUID{}, false
	}
	j, err := h.svc.GetJob(r.Context(), jobID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return uuid.UUID{}, false
	}
	poolOrg, err := h.svc.OrgOfPool(r.Context(), j.PoolID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return uuid.UUID{}, false
	}
	if poolOrg != orgID {
		httpserver.WriteDomainError(w, r, domerr.New(domerr.CodeNotFound, "tool job not found"))
		return uuid.UUID{}, false
	}
	return jobID, true
}

func pathUUID(w http.ResponseWriter, r *http.Request, param, what string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid "+what+" id")
		return uuid.UUID{}, false
	}
	return id, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func actorID(r *http.Request) *uuid.UUID {
	p := httpserver.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(p.UserID)
	if err != nil {
		return nil
	}
	return &id
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
