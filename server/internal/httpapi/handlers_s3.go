package httpapi

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/logging"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/profile"
)

// --- Sessions ---

func (h *handlers) getMySessions(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.plans.GetMySessions(r.Context(), caller)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) listLinkSessions(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.plans.ListLinkSessions(r.Context(), caller, chi.URLParam(r, "link_id"), r.URL.Query().Get("status"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) createSession(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Title     string                `json:"title"`
		Notes     string                `json:"notes"`
		Position  *int32                `json:"position"`
		Exercises []plans.ExerciseInput `json:"exercises"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, draft, err := h.plans.CreateSession(r.Context(), caller, chi.URLParam(r, "link_id"), plans.CreateSessionInput{
		Title:          req.Title,
		Notes:          req.Notes,
		Position:       req.Position,
		Exercises:      req.Exercises,
		DraftRationale: r.Header.Get(headerDraftRationale),
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	if draft != nil {
		WriteJSON(w, http.StatusAccepted, drafts.DraftEnvelope{Draft: *draft})
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *handlers) getSession(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.plans.GetSession(r.Context(), caller, chi.URLParam(r, "id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) patchSession(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Title     *string                `json:"title"`
		Notes     *string                `json:"notes"`
		Position  *int32                 `json:"position"`
		Exercises *[]plans.ExerciseInput `json:"exercises"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	in := plans.UpdateSessionInput{
		Title:          req.Title,
		Notes:          req.Notes,
		Position:       req.Position,
		DraftRationale: r.Header.Get(headerDraftRationale),
	}
	if req.Exercises != nil {
		in.HasExercises = true
		in.Exercises = *req.Exercises
	}
	res, draft, err := h.plans.UpdateSession(r.Context(), caller, chi.URLParam(r, "id"), in)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	if draft != nil {
		WriteJSON(w, http.StatusAccepted, drafts.DraftEnvelope{Draft: *draft})
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) deleteSession(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	if err := h.plans.DeleteSession(r.Context(), caller, chi.URLParam(r, "id")); err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) reorderSessions(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		SessionIDs []string `json:"session_ids"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.plans.ReorderSessions(r.Context(), caller, chi.URLParam(r, "link_id"), req.SessionIDs)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) copySession(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		LinkID string `json:"link_id"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.plans.CopySession(r.Context(), caller, chi.URLParam(r, "id"), req.LinkID)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

// --- Logging, Check-ins, History, Progress ---

func (h *handlers) logSession(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ID          string                `json:"id"`
		StartedAt   *time.Time            `json:"started_at"`
		CompletedAt *time.Time            `json:"completed_at"`
		Notes       string                `json:"notes"`
		Sets        []logging.SetLogInput `json:"sets"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	if req.CompletedAt == nil {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "completed_at: is required")
		return
	}
	res, created, err := h.logging.LogSession(r.Context(), caller, chi.URLParam(r, "id"), logging.LogSessionInput{
		ID:          req.ID,
		StartedAt:   req.StartedAt,
		CompletedAt: *req.CompletedAt,
		Notes:       req.Notes,
		Sets:        req.Sets,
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

func (h *handlers) skipSession(w http.ResponseWriter, r *http.Request) {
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
	res, err := h.logging.SkipSession(r.Context(), caller, chi.URLParam(r, "id"), req.Reason)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) submitCheckIn(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ID        string   `json:"id"`
		Effort    int32    `json:"effort"`
		Feeling   int32    `json:"feeling"`
		Pain      *bool    `json:"pain"`
		PainAreas []string `json:"pain_areas"`
		Note      string   `json:"note"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	if req.Pain == nil {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "pain: is required")
		return
	}
	res, created, err := h.logging.SubmitCheckIn(r.Context(), caller, chi.URLParam(r, "id"), logging.CheckInInput{
		ID:        req.ID,
		Effort:    req.Effort,
		Feeling:   req.Feeling,
		Pain:      *req.Pain,
		PainAreas: req.PainAreas,
		Note:      req.Note,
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

func (h *handlers) listLinkHistory(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	res, err := h.logging.ListHistory(r.Context(), caller, chi.URLParam(r, "link_id"), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) getLinkProgress(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.logging.GetProgress(r.Context(), caller, chi.URLParam(r, "link_id"), r.URL.Query().Get("exercise_id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

// --- Client Profile ---

func (h *handlers) getProfileOptions(w http.ResponseWriter, r *http.Request) {
	if _, ok := callerFromRequest(w, r); !ok {
		return
	}
	WriteJSON(w, http.StatusOK, profile.Options())
}

func (h *handlers) getLinkProfile(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.profile.GetLatest(r.Context(), caller, chi.URLParam(r, "link_id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) patchLinkProfile(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		BaseVersion     *int32                `json:"base_version"`
		About           *string               `json:"about"`
		ExperienceLevel *string               `json:"experience_level"`
		TrainingFocus   *[]string             `json:"training_focus"`
		InjuryAreas     *[]string             `json:"injury_areas"`
		DaysPerWeek     profile.OptionalInt32 `json:"days_per_week"`
		SessionMinutes  profile.OptionalInt32 `json:"session_minutes"`
		CurrentRoutine  *string               `json:"current_routine"`
		Goals           *string               `json:"goals"`
		Injuries        *string               `json:"injuries"`
		Equipment       *string               `json:"equipment"`
		Schedule        *string               `json:"schedule"`
		Preferences     *string               `json:"preferences"`
		Summary         *string               `json:"summary"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	if req.BaseVersion == nil {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "base_version: is required")
		return
	}
	res, draft, err := h.profile.PatchProfile(r.Context(), caller, chi.URLParam(r, "link_id"), profile.PatchInput{
		BaseVersion:     *req.BaseVersion,
		About:           req.About,
		ExperienceLevel: req.ExperienceLevel,
		TrainingFocus:   req.TrainingFocus,
		InjuryAreas:     req.InjuryAreas,
		DaysPerWeek:     req.DaysPerWeek,
		SessionMinutes:  req.SessionMinutes,
		CurrentRoutine:  req.CurrentRoutine,
		Goals:           req.Goals,
		Injuries:        req.Injuries,
		Equipment:       req.Equipment,
		Schedule:        req.Schedule,
		Preferences:     req.Preferences,
		Summary:         req.Summary,
		DraftRationale:  r.Header.Get(headerDraftRationale),
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	if draft != nil {
		WriteJSON(w, http.StatusAccepted, drafts.DraftEnvelope{Draft: *draft})
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) listLinkProfileVersions(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	res, err := h.profile.ListVersions(r.Context(), caller, chi.URLParam(r, "link_id"), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}
