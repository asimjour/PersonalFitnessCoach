package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
)

const headerDraftRationale = "X-Draft-Rationale"

// --- Drafts ---

func (h *handlers) listDrafts(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := h.drafts.List(r.Context(), caller, drafts.ListInput{
		Status: q.Get("status"),
		LinkID: q.Get("link_id"),
		Cursor: q.Get("cursor"),
		Limit:  limit,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) approveDraft(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Payload json.RawMessage `json:"payload"`
	}
	if err := DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.drafts.Approve(r.Context(), caller, chi.URLParam(r, "id"), req.Payload)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) rejectDraft(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.drafts.Reject(r.Context(), caller, chi.URLParam(r, "id"), req.Reason)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

// --- Escalations ---

func (h *handlers) createEscalation(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Reason     string `json:"reason"`
		Note       string `json:"note"`
		SourceType string `json:"source_type"`
		SourceID   string `json:"source_id"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.escalations.Create(r.Context(), caller, chi.URLParam(r, "link_id"), escalations.CreateInput{
		Reason:     req.Reason,
		Note:       req.Note,
		SourceType: req.SourceType,
		SourceID:   req.SourceID,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *handlers) listEscalations(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := h.escalations.List(r.Context(), caller, escalations.ListInput{
		Status: q.Get("status"),
		LinkID: q.Get("link_id"),
		Cursor: q.Get("cursor"),
		Limit:  limit,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) updateEscalation(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Status         string `json:"status"`
		ResolutionNote string `json:"resolution_note"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.escalations.Update(r.Context(), caller, chi.URLParam(r, "id"), escalations.UpdateInput{
		Status:         req.Status,
		ResolutionNote: req.ResolutionNote,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}
