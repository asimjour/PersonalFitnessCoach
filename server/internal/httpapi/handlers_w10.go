package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

func (h *handlers) patchExercise(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ImageID string `json:"image_id"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	if req.ImageID == "" {
		WriteDomainError(w, r, h.logger, domain.ValidationError("image_id", "is required"))
		return
	}
	ex, err := h.exercises.PatchImage(r.Context(), caller, chi.URLParam(r, "id"), req.ImageID)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, ex)
}
