package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	CodeInternal        = "internal"
)

// MaxBodyBytes limits JSON request bodies to 1 MiB (docs/spec/05-api.md §5.1).
const MaxBodyBytes int64 = 1 << 20

// ErrorBody represents the standard API error payload.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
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

// WriteError writes a standardized JSON error response.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, ErrorResponse{
		Error: ErrorBody{
			Code:    code,
			Message: message,
		},
	})
}

var errBodyTooLarge = errors.New("request body exceeds limit")

// DecodeJSON decodes a JSON request body strictly (rejecting unknown fields and bodies > 1 MiB).
// On error, it writes the appropriate HTTP error response and returns a non-nil error.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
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
