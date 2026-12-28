package domain

import (
	"errors"
	"fmt"
)

// Typed sentinel errors mapped to HTTP status codes in internal/httpapi.
var (
	ErrValidation      = errors.New("validation failed")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrExpired         = errors.New("expired")
	ErrRateLimited     = errors.New("rate limited")
	ErrAIFailed        = errors.New("ai failed")
)

// ValidationError returns a field-scoped validation error wrapping ErrValidation.
func ValidationError(field, msg string) error {
	return fmt.Errorf("%w: %s: %s", ErrValidation, field, msg)
}

// ValidationErrorf returns a formatted field-scoped validation error wrapping ErrValidation.
func ValidationErrorf(field, format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrValidation, field, fmt.Sprintf(format, args...))
}
