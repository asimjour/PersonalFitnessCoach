package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	gcs "cloud.google.com/go/storage"
)

// GCS implements Store backed by a private Google Cloud Storage bucket with V4 signed URLs.
type GCS struct {
	client  *gcs.Client
	bucket  string
	signURL func(object string, opts *gcs.SignedURLOptions) (string, error)
}

// NewGCS creates a Google Cloud Storage Store using Application Default Credentials.
func NewGCS(ctx context.Context, bucket string) (*GCS, error) {
	client, err := gcs.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("create gcs client: %w", err)
	}
	return &GCS{
		client: client,
		bucket: bucket,
		signURL: func(object string, opts *gcs.SignedURLOptions) (string, error) {
			return client.Bucket(bucket).SignedURL(object, opts)
		},
	}, nil
}

// NewGCSWithSigner creates a GCS Store with an injected URL signer for unit tests.
func NewGCSWithSigner(bucket string, signURL func(object string, opts *gcs.SignedURLOptions) (string, error)) *GCS {
	return &GCS{
		bucket:  bucket,
		signURL: signURL,
	}
}

// Close releases the underlying GCS client resources.
func (g *GCS) Close() error {
	if g.client == nil {
		return nil
	}
	return g.client.Close()
}

// SignedUploadURL generates a V4 signed POST URL for initiating a GCS resumable upload
// valid for UploadURLTTL (1h, R-V1, W-V2).
func (g *GCS) SignedUploadURL(_ context.Context, path, contentType string, _ int64, now time.Time) (SignedUpload, error) {
	exp := now.UTC().Add(UploadURLTTL)
	signedURL, err := g.signURL(path, &gcs.SignedURLOptions{
		Scheme:      gcs.SigningSchemeV4,
		Method:      http.MethodPost,
		ContentType: contentType,
		Headers:     []string{"x-goog-resumable:start"},
		Expires:     exp,
	})
	if err != nil {
		return SignedUpload{}, fmt.Errorf("sign gcs upload url: %w", err)
	}
	return SignedUpload{
		URL:    signedURL,
		Method: http.MethodPost,
		Headers: map[string]string{
			"Content-Type":     contentType,
			"x-goog-resumable": "start",
		},
		ExpiresAt: exp,
	}, nil
}

// SignedDownloadURL generates a V4 signed GET URL valid for DownloadURLTTL (15m, R-V4)
// and pins response-content-type to the stored Content-Type (R-V1).
func (g *GCS) SignedDownloadURL(_ context.Context, path, contentType string, now time.Time) (SignedDownload, error) {
	exp := now.UTC().Add(DownloadURLTTL)
	opts := &gcs.SignedURLOptions{
		Scheme:  gcs.SigningSchemeV4,
		Method:  http.MethodGet,
		Expires: exp,
	}
	if ct := strings.TrimSpace(contentType); ct != "" {
		opts.QueryParameters = url.Values{
			"response-content-type": []string{ct},
		}
	}
	signedURL, err := g.signURL(path, opts)
	if err != nil {
		return SignedDownload{}, fmt.Errorf("sign gcs download url: %w", err)
	}
	return SignedDownload{
		URL:       signedURL,
		ExpiresAt: exp,
	}, nil
}

// Stat inspects the GCS object metadata (R-V2).
func (g *GCS) Stat(ctx context.Context, path string) (ObjectInfo, error) {
	attrs, err := g.client.Bucket(g.bucket).Object(path).Attrs(ctx)
	if err != nil {
		if errors.Is(err, gcs.ErrObjectNotExist) {
			return ObjectInfo{}, ErrNotFound
		}
		return ObjectInfo{}, fmt.Errorf("stat gcs object: %w", err)
	}
	return ObjectInfo{
		SizeBytes:   attrs.Size,
		ContentType: attrs.ContentType,
	}, nil
}

// Delete removes the GCS object; missing objects are treated as already deleted (R-V7).
func (g *GCS) Delete(ctx context.Context, path string) error {
	err := g.client.Bucket(g.bucket).Object(path).Delete(ctx)
	if err != nil && !errors.Is(err, gcs.ErrObjectNotExist) {
		return fmt.Errorf("delete gcs object: %w", err)
	}
	return nil
}
