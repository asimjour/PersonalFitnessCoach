package httpapi

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/meetings"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/messages"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/videos"
)

// --- Videos & Feedback Threads ---

func (h *handlers) createVideoUpload(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ID           string `json:"id"`
		ContentType  string `json:"content_type"`
		DurationMs   int32  `json:"duration_ms"`
		SizeBytes    int64  `json:"size_bytes"`
		SessionLogID string `json:"session_log_id"`
		ExerciseID   string `json:"exercise_id"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, created, err := h.videos.CreateUpload(r.Context(), caller, videos.CreateVideoInput{
		ID:           req.ID,
		ContentType:  req.ContentType,
		DurationMs:   req.DurationMs,
		SizeBytes:    req.SizeBytes,
		SessionLogID: req.SessionLogID,
		ExerciseID:   req.ExerciseID,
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

func (h *handlers) completeVideoUpload(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.videos.CompleteUpload(r.Context(), caller, chi.URLParam(r, "id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) getVideoDownload(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.videos.DownloadURL(r.Context(), caller, chi.URLParam(r, "id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) createVideoThread(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ID       string   `json:"id"`
		VideoIDs []string `json:"video_ids"`
		Question string   `json:"question"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, created, err := h.videos.CreateThread(r.Context(), caller, chi.URLParam(r, "link_id"), videos.CreateThreadInput{
		ID:       req.ID,
		VideoIDs: req.VideoIDs,
		Question: req.Question,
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

func (h *handlers) listAllVideoThreads(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := h.videos.ListAllThreads(r.Context(), caller, q.Get("status"), q.Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) listVideoThreads(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := h.videos.ListThreads(r.Context(), caller, chi.URLParam(r, "link_id"), q.Get("status"), q.Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) getVideoThread(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.videos.GetThread(r.Context(), caller, chi.URLParam(r, "id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) postVideoComment(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ID          string `json:"id"`
		VideoID     string `json:"video_id"`
		TimestampMs *int32 `json:"timestamp_ms"`
		Body        string `json:"body"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, draft, created, err := h.videos.PostComment(r.Context(), caller, chi.URLParam(r, "id"), videos.PostCommentInput{
		ID:             req.ID,
		VideoID:        req.VideoID,
		TimestampMs:    req.TimestampMs,
		Body:           req.Body,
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
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	WriteJSON(w, status, res)
}

func (h *handlers) closeVideoThread(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	res, err := h.videos.CloseThread(r.Context(), caller, chi.URLParam(r, "id"))
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

// --- Conversation Messages ---

func (h *handlers) listMessages(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	res, err := h.messages.List(r.Context(), caller, chi.URLParam(r, "link_id"), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) postMessage(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		ID   string `json:"id"`
		Body string `json:"body"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, draft, created, err := h.messages.Post(r.Context(), caller, chi.URLParam(r, "link_id"), messages.PostInput{
		ID:             req.ID,
		Body:           req.Body,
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
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	WriteJSON(w, status, res)
}

// --- Meetings ---

func (h *handlers) requestMeeting(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Note           string `json:"note"`
		PreferredTimes string `json:"preferred_times"`
	}
	if err := DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.meetings.Request(r.Context(), caller, chi.URLParam(r, "link_id"), meetings.RequestInput{
		Note:           req.Note,
		PreferredTimes: req.PreferredTimes,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusCreated, res)
}

func (h *handlers) listMeetings(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	res, err := h.meetings.List(r.Context(), caller, chi.URLParam(r, "link_id"), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) updateMeeting(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Action      string     `json:"action"`
		ScheduledAt *time.Time `json:"scheduled_at"`
		MeetURL     string     `json:"meet_url"`
		Note        string     `json:"note"`
	}
	if err := DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := h.meetings.Update(r.Context(), caller, chi.URLParam(r, "id"), meetings.UpdateInput{
		Action:      req.Action,
		ScheduledAt: req.ScheduledAt,
		MeetURL:     req.MeetURL,
		Note:        req.Note,
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}
