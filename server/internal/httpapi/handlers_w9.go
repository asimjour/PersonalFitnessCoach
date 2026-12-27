package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/images"
)

func (h *handlers) createImageUpload(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ID          string `json:"id"`
		Purpose     string `json:"purpose"`
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, created, err := h.images.CreateUpload(r.Context(), caller, images.CreateUploadInput{
		ID:          req.ID,
		Purpose:     req.Purpose,
		ContentType: req.ContentType,
		SizeBytes:   req.SizeBytes,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	WriteJSON(w, status, res)
}

func (h *handlers) completeImageUpload(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.images.CompleteUpload(r.Context(), caller, chi.URLParam(r, "id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) putMyPhoto(w http.ResponseWriter, r *http.Request) {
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
	res, err := h.actors.SetMyPhoto(r.Context(), caller, req.ImageID)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) deleteMyPhoto(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.actors.DeleteMyPhoto(r.Context(), caller)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) adminSetActorPhoto(w http.ResponseWriter, r *http.Request) {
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
	res, err := h.actors.AdminSetActorPhoto(r.Context(), caller, chi.URLParam(r, "id"), req.ImageID)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) getCoachProfile(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.matching.GetCoachProfile(r.Context(), caller, chi.URLParam(r, "id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}
