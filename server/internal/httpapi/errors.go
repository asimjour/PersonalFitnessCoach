package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// Error codes defined in docs/spec/05-api.md §5.1.
const (
	CodeBadRequest      = "bad_request"
	CodeUnauthenticated = "unauthenticated"
	CodeForbidden       = "forbidden"
	CodeNotFound        = "not_found"
	CodeConflict        = "conflict"
	CodeExpired         = "expired"
	CodeTooLarge        = "too_large"
	CodeRateLimited     = "rate_limited"
	CodeAIFailed        = "ai_failed"
	CodeInternal        = "internal"
)

// MaxBodyBytes limits JSON request bodies to 1 MiB (docs/spec/05-api.md §5.1).
const MaxBodyBytes int64 = 1 << 20

// ErrorBody represents the standard API error payload.
type ErrorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// ErrorResponse wraps ErrorBody under the top-level "error" key.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// WriteJSON encodes v as JSON with the given HTTP status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes a standardized JSON error response including the request_id if present.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, ErrorResponse{
		Error: ErrorBody{
			Code:      code,
			Message:   message,
			RequestID: w.Header().Get("X-Request-Id"),
		},
	})
}

// WriteDomainError maps domain sentinel errors to HTTP status codes and standardized error bodies.
func WriteDomainError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	switch {
	case errors.Is(err, domain.ErrValidation):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, cleanErrMsg(err, domain.ErrValidation))
	case errors.Is(err, domain.ErrUnauthenticated):
		WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "authentication required")
	case errors.Is(err, domain.ErrForbidden):
		WriteError(w, http.StatusForbidden, CodeForbidden, cleanErrMsg(err, domain.ErrForbidden))
	case errors.Is(err, domain.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, cleanErrMsg(err, domain.ErrNotFound))
	case errors.Is(err, domain.ErrConflict):
		WriteError(w, http.StatusConflict, CodeConflict, cleanErrMsg(err, domain.ErrConflict))
	case errors.Is(err, domain.ErrExpired):
		WriteError(w, http.StatusGone, CodeExpired, cleanErrMsg(err, domain.ErrExpired))
	case errors.Is(err, domain.ErrRateLimited):
		WriteError(w, http.StatusTooManyRequests, CodeRateLimited, cleanErrMsg(err, domain.ErrRateLimited))
	case errors.Is(err, domain.ErrAIFailed):
		WriteError(w, http.StatusBadGateway, CodeAIFailed, cleanErrMsg(err, domain.ErrAIFailed))
	default:
		logger.Error("unhandled domain error",
			"request_id", middleware.GetReqID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"error", err,
		)
		WriteError(w, http.StatusInternalServerError, CodeInternal, "internal server error")
	}
}

func cleanErrMsg(err, sentinel error) string {
	msg := err.Error()
	prefix := sentinel.Error() + ": "
	if strings.HasPrefix(msg, prefix) {
		return strings.TrimPrefix(msg, prefix)
	}
	return msg
}

var errBodyTooLarge = errors.New("request body exceeds limit")

// DecodeJSON decodes a JSON request body strictly (rejecting unknown fields and bodies > 1 MiB).
// On error, it writes the appropriate HTTP error response and returns a non-nil error.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return decodeJSON(w, r, dst, false)
}

// DecodeOptionalJSON decodes an optional JSON request body; an empty body succeeds cleanly.
func DecodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return decodeJSON(w, r, dst, true)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, allowEmpty bool) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		if allowEmpty && errors.Is(err, io.EOF) {
			return nil
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge, "request body exceeds 1 MiB limit")
			return fmt.Errorf("decode json: %w", errBodyTooLarge)
		}
		WriteError(w, http.StatusBadRequest, CodeBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return fmt.Errorf("decode json: %w", err)
	}

	if err := dec.Decode(&struct{}{}); err != io.EOF {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "request body must contain a single JSON object")
		return fmt.Errorf("decode json: trailing data")
	}

	return nil
}

func parseLimitParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return 0, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit: must be an integer")
		return 0, false
	}
	return n, true
}
