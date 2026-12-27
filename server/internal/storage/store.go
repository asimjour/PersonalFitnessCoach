package storage

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned by Store.Stat or Store.Read when the object does not exist in storage.
var ErrNotFound = errors.New("storage object not found")

const (
	// UploadURLTTL is the 1-hour lifetime of signed upload URLs (R-V1, R-IM1).
	UploadURLTTL = time.Hour
	// DownloadURLTTL is the 15-minute lifetime of signed download URLs (R-V4).
	DownloadURLTTL = 15 * time.Minute
)

// SignedUpload describes a signed direct-upload request returned to clients (R-V1, R-IM1).
type SignedUpload struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// SignedDownload describes a signed download URL returned to any authorized relation (R-V4, R-IM3).
type SignedDownload struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ObjectInfo describes an uploaded object verified during /complete (R-V2, R-IM2).
type ObjectInfo struct {
	SizeBytes   int64
	ContentType string
}

// Store abstracts object storage (GCS in dev/prod, local disk in local/test).
type Store interface {
	// SignedUploadURL returns a signed upload URL for videos (GCS resumable POST / Local PUT).
	SignedUploadURL(ctx context.Context, path, contentType string, sizeBytes int64, now time.Time) (SignedUpload, error)
	// SignedSinglePutURL returns a signed single-PUT upload URL for images (R-IM1).
	SignedSinglePutURL(ctx context.Context, path, contentType string, sizeBytes int64, now time.Time) (SignedUpload, error)
	// SignedDownloadURL returns a signed GET URL valid for DownloadURLTTL (15m, R-V4).
	SignedDownloadURL(ctx context.Context, path, contentType string, now time.Time) (SignedDownload, error)
	// SignedDownloadURLWithWindow returns a signed GET URL with explicit start and expiry timestamps
	// so image URLs stay identical within each hour for browser caching (R-IM3).
	SignedDownloadURLWithWindow(ctx context.Context, path, contentType string, startTime, expiresAt time.Time) (SignedDownload, error)
	// Stat checks that an object exists and returns its byte size and content type.
	Stat(ctx context.Context, path string) (ObjectInfo, error)
	// Read returns up to maxBytes of an object's contents (used to decode/re-encode uploaded images, R-IM2).
	Read(ctx context.Context, path string, maxBytes int64) ([]byte, error)
	// Write stores raw bytes at path with the given contentType (used for processed images/<id>.jpg, R-IM2).
	Write(ctx context.Context, path, contentType string, data []byte) error
	// Delete removes an object from storage; missing objects are not an error.
	Delete(ctx context.Context, path string) error
}
