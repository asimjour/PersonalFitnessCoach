package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
)

const headerTickSecret = "X-Tick-Secret"

func (h *handlers) runInternalTick(w http.ResponseWriter, r *http.Request) {
	if h.tickSecret == "" {
		WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "tick secret not configured")
		return
	}
	got := r.Header.Get(headerTickSecret)
	if subtle.ConstantTimeCompare([]byte(got), []byte(h.tickSecret)) != 1 {
		WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "invalid tick secret")
		return
	}
	res, err := h.briefing.RunTick(r.Context())
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) getCoachBriefing(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	var since *time.Time
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "since: must be an RFC 3339 timestamp")
			return
		}
		since = &parsed
	}
	res, err := h.briefing.GetBriefing(r.Context(), caller, since)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}
