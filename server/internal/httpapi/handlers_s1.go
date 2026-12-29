package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/actors"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/exercises"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/matching"
)

func callerFromRequest(w http.ResponseWriter, r *http.Request) (db.Actor, bool) {
	actor, ok := auth.ActorFromContext(r.Context())
	if !ok {
		WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "authentication required")
		return db.Actor{}, false
	}
	return actor, true
}

func (h *handlers) getMe(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.actors.GetMe(r.Context(), caller)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

type optionalNullableBool struct {
	Set   bool
	Value *bool
}

func (o *optionalNullableBool) UnmarshalJSON(data []byte) error {
	o.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		o.Value = nil
		return nil
	}
	var b bool
	if err := json.Unmarshal(trimmed, &b); err != nil {
		return err
	}
	o.Value = &b
	return nil
}

func (h *handlers) patchMe(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		DisplayName       *string              `json:"display_name"`
		UnitPref          *string              `json:"unit_pref"`
		Timezone          *string              `json:"timezone"`
		AIPlanningConsent optionalNullableBool `json:"ai_planning_consent"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.actors.PatchMe(r.Context(), caller, actors.PatchMeInput{
		DisplayName:          req.DisplayName,
		UnitPref:             req.UnitPref,
		Timezone:             req.Timezone,
		AIPlanningConsent:    req.AIPlanningConsent.Value,
		SetAIPlanningConsent: req.AIPlanningConsent.Set,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) postDevice(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		FCMToken string `json:"fcm_token"`
		Platform string `json:"platform"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	if err := h.actors.UpsertDevice(r.Context(), caller, req.FCMToken, req.Platform); err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) deleteDevice(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	token := chi.URLParam(r, "fcm_token")
	if err := h.actors.DeleteDevice(r.Context(), caller, token); err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) adminAdvanceClock(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Seconds int64 `json:"seconds"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	now, err := h.actors.AdvanceClock(r.Context(), caller, req.Seconds)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, timeResponse{Now: now.UTC().Format(time.RFC3339)})
}

func (h *handlers) adminCreateAgent(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		DisplayName string   `json:"display_name"`
		Role        string   `json:"role"`
		Bio         string   `json:"bio"`
		Specialties []string `json:"specialties"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.actors.CreateAgent(r.Context(), caller, actors.CreateAgentInput{
		DisplayName: req.DisplayName,
		Role:        req.Role,
		Bio:         req.Bio,
		Specialties: req.Specialties,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *handlers) adminIssueKey(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Label string `json:"label"`
	}
	if err := DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.actors.IssueAPIKey(r.Context(), caller, chi.URLParam(r, "id"), req.Label)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *handlers) adminRevokeKey(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	if err := h.actors.RevokeAPIKey(r.Context(), caller, chi.URLParam(r, "key_id")); err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) adminSetRole(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.actors.SetActorRole(r.Context(), caller, chi.URLParam(r, "id"), req.Role)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) adminSetSupervisor(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		SupervisorID string `json:"supervisor_id"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.actors.SetCoachSupervisor(r.Context(), caller, chi.URLParam(r, "id"), req.SupervisorID)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) adminLinkAssistant(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		AssistantID string `json:"assistant_id"`
		CoachID     string `json:"coach_id"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	if err := h.actors.LinkAssistant(r.Context(), caller, req.AssistantID, req.CoachID); err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, map[string]string{
		"assistant_id": req.AssistantID,
		"coach_id":     req.CoachID,
	})
}

func (h *handlers) adminUnlinkAssistant(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	if err := h.actors.UnlinkAssistant(r.Context(), caller, chi.URLParam(r, "assistant_id"), chi.URLParam(r, "coach_id")); err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) adminListActors(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := h.actors.ListActors(r.Context(), caller, q.Get("role"), q.Get("kind"), q.Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) listCoaches(w http.ResponseWriter, r *http.Request) {
	if _, ok := callerFromRequest(w, r); !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	res, err := h.matching.ListCoaches(r.Context(), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) postMeCoach(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		CoachID string `json:"coach_id"`
		Auto    bool   `json:"auto"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.matching.PickOrAutoAssign(r.Context(), caller, req.CoachID, req.Auto)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) patchCoachProfile(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Bio              *string   `json:"bio"`
		Specialties      *[]string `json:"specialties"`
		AcceptingClients *bool     `json:"accepting_clients"`
		MaxClients       *int32    `json:"max_clients"`
		AIInstructions   *string   `json:"ai_instructions"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	in := matching.PatchCoachProfileInput{
		Bio:              req.Bio,
		AcceptingClients: req.AcceptingClients,
		MaxClients:       req.MaxClients,
		AIInstructions:   req.AIInstructions,
	}
	if req.Specialties != nil {
		in.HasSpecialties = true
		in.Specialties = *req.Specialties
	}
	res, err := h.matching.PatchCoachProfile(r.Context(), caller, in)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) listClients(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	res, err := h.matching.ListClients(r.Context(), caller, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) getLink(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.matching.GetLink(r.Context(), caller, chi.URLParam(r, "link_id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) createInvitation(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.matching.CreateInvitation(r.Context(), caller)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *handlers) listInvitations(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	res, err := h.matching.ListInvitations(r.Context(), caller, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) getInvitation(w http.ResponseWriter, r *http.Request) {
	if _, ok := callerFromRequest(w, r); !ok {
		return
	}
	res, err := h.matching.GetInvitation(r.Context(), chi.URLParam(r, "token"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.matching.AcceptInvitation(r.Context(), caller, chi.URLParam(r, "token"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) listExercises(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := h.exercises.List(r.Context(), caller, q.Get("q"), q.Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) createExercise(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		MuscleGroup string `json:"muscle_group"`
		Equipment   string `json:"equipment"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.exercises.Create(r.Context(), caller, exercises.CreateInput{
		Name:        req.Name,
		Description: req.Description,
		MuscleGroup: req.MuscleGroup,
		Equipment:   req.Equipment,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}
