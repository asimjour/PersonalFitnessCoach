package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// TimeoutFunc derives a timeout context from parent (defaults to context.WithTimeout in production;
// injectable in tests for deterministic virtual-clock timeout testing).
type TimeoutFunc func(parent context.Context, d time.Duration) (context.Context, context.CancelFunc)

// IsAIProposalTimeoutRoute matches ONLY the two exact AI proposal routes that need the 55-second
// server timeout (fitting inside Firebase Hosting's 60-second rewrite limit, R-AI2):
//   - POST /v1/links/{link_id}/session-proposals
//   - POST /v1/sessions/{id}/regenerate
//
// Matching exact path structure prevents any future route ending in /regenerate or /session-proposals
// from inheriting the longer timeout by accident.
func IsAIProposalTimeoutRoute(method, path string) bool {
	if method != http.MethodPost {
		return false
	}
	trimmed := strings.TrimPrefix(path, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 4 || parts[0] != "v1" || parts[2] == "" {
		return false
	}
	return (parts[1] == "links" && parts[3] == "session-proposals") ||
		(parts[1] == "sessions" && parts[3] == "regenerate")
}

// RouteAwareTimeout gives the two exact AI proposal routes a 55-second server timeout while
// keeping all other routes at the default 30-second timeout (R-AI2).
func RouteAwareTimeout(defaultTimeout, aiTimeout time.Duration, timeoutFn TimeoutFunc) func(http.Handler) http.Handler {
	if timeoutFn == nil {
		timeoutFn = context.WithTimeout
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d := defaultTimeout
			if IsAIProposalTimeoutRoute(r.Method, r.URL.Path) {
				d = aiTimeout
			}
			ctx, cancel := timeoutFn(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func (h *handlers) getLinkAIInstructions(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.matching.GetLinkAIInstructions(r.Context(), caller, chi.URLParam(r, "link_id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) putLinkAIInstructions(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.matching.UpdateLinkAIInstructions(r.Context(), caller, chi.URLParam(r, "link_id"), req.Text)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) createSessionProposal(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if err := DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.plans.CreateProposal(r.Context(), caller, chi.URLParam(r, "link_id"), req.Note)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *handlers) acceptSessionProposal(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Position *int32 `json:"position"`
	}
	if err := DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.plans.AcceptProposal(r.Context(), caller, chi.URLParam(r, "id"), req.Position)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) regenerateSessionProposal(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if err := DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.plans.RegenerateProposal(r.Context(), caller, chi.URLParam(r, "id"), req.Note)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}
