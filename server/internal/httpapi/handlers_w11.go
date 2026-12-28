package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// routeAwareTimeout gives AI proposal generation/regeneration routes a longer server timeout
// (55s, fitting safely inside Firebase Hosting's 60s rewrite limit) while keeping all other
// routes at the default 30s timeout (R-AI2).
func routeAwareTimeout(defaultTimeout, aiTimeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d := defaultTimeout
			if r.Method == http.MethodPost &&
				(strings.HasSuffix(r.URL.Path, "/session-proposals") ||
					strings.HasSuffix(r.URL.Path, "/regenerate")) {
				d = aiTimeout
			}
			ctx, cancel := context.WithTimeout(r.Context(), d)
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
