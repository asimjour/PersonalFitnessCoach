package storage

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned by Store.Stat when the object does not exist in storage.
var ErrNotFound = errors.New("storage object not found")

const (
	// UploadURLTTL is the 1-hour lifetime of signed upload URLs (R-V1).
	UploadURLTTL = time.Hour
	// DownloadURLTTL is the 15-minute lifetime of signed download URLs (R-V4).
	DownloadURLTTL = 15 * time.Minute
)

// SignedUpload describes a signed direct-upload request returned to clients (R-V1).
type SignedUpload struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// SignedDownload describes a signed download URL returned to any authorized relation (R-V4).
type SignedDownload struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ObjectInfo describes an uploaded object verified during /complete (R-V2).
type ObjectInfo struct {
	SizeBytes   int64
	ContentType string
}

// Store abstracts video object storage (GCS in dev/prod, local disk in local/test).
type Store interface {
	SignedUploadURL(ctx context.Context, path, contentType string, sizeBytes int64, now time.Time) (SignedUpload, error)
	SignedDownloadURL(ctx context.Context, path, contentType string, now time.Time) (SignedDownload, error)
	Stat(ctx context.Context, path string) (ObjectInfo, error)
	Delete(ctx context.Context, path string) error
}
