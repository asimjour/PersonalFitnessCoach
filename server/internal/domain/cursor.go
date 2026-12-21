package domain

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
)

// TimeIDCursor is an opaque pagination cursor over (timestamp, uuid) ordering.
type TimeIDCursor struct {
	Time time.Time `json:"t"`
	ID   string    `json:"id"`
}

// NameIDCursor is an opaque pagination cursor over (name, uuid) ordering.
type NameIDCursor struct {
	Name string `json:"n"`
	ID   string `json:"id"`
}

// EncodeCursor encodes a cursor struct as an opaque URL-safe base64 string.
func EncodeCursor(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodeCursor decodes an opaque URL-safe base64 cursor string into dst.
func DecodeCursor(raw string, dst any) error {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return ValidationError("cursor", "invalid cursor encoding")
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return ValidationError("cursor", "malformed cursor payload")
	}
	return nil
}

// NormalizeLimit clamps a requested list limit to [1, maxLimit] with a default.
func NormalizeLimit(limit, defaultLimit, maxLimit int) (int, error) {
	if limit == 0 {
		return defaultLimit, nil
	}
	if limit < 1 || limit > maxLimit {
		return 0, ValidationErrorf("limit", "must be between 1 and %d", maxLimit)
	}
	return limit, nil
}
