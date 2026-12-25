package httpapi

import (
	"net/http"
	"strings"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
)

func (h *handlers) listEvents(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimitParam(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var types []string
	if rawTypes := strings.TrimSpace(q.Get("types")); rawTypes != "" {
		types = strings.Split(rawTypes, ",")
	}
	res, err := h.events.List(r.Context(), caller, events.ListInput{
		After:  q.Get("after"),
		Limit:  limit,
		Types:  types,
		LinkID: q.Get("link_id"),
	})
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, res)
}

type eventCursorResponse struct {
	Cursor string `json:"cursor"`
}

func (h *handlers) getEventsCursor(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(w, r)
	if !ok {
		return
	}
	cursor, err := h.events.GetCursor(r.Context(), caller)
	if err != nil {
		WriteDomainError(w, r, h.logger, err)
		return
	}
	WriteJSON(w, http.StatusOK, eventCursorResponse{Cursor: cursor})
}
