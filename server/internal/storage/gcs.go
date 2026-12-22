package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	gcs "cloud.google.com/go/storage"
)

// GCS implements Store backed by a private Google Cloud Storage bucket with V4 signed URLs.
type GCS struct {
	client *gcs.Client
	bucket string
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
	}, nil
}

// Close releases the underlying GCS client resources.
func (g *GCS) Close() error {
	if g.client == nil {
		return nil
	}
	return g.client.Close()
}

// SignedUploadURL generates a V4 signed PUT URL valid for UploadURLTTL (1h, R-V1).
func (g *GCS) SignedUploadURL(_ context.Context, path, contentType string, _ int64, now time.Time) (SignedUpload, error) {
	exp := now.UTC().Add(UploadURLTTL)
	signedURL, err := g.client.Bucket(g.bucket).SignedURL(path, &gcs.SignedURLOptions{
		Scheme:      gcs.SigningSchemeV4,
		Method:      http.MethodPut,
		ContentType: contentType,
		Expires:     exp,
	})
	if err != nil {
		return SignedUpload{}, fmt.Errorf("sign gcs upload url: %w", err)
	}
	return SignedUpload{
		URL:    signedURL,
		Method: http.MethodPut,
		Headers: map[string]string{
			"Content-Type": contentType,
		},
		ExpiresAt: exp,
	}, nil
}

// SignedDownloadURL generates a V4 signed GET URL valid for DownloadURLTTL (15m, R-V4).
func (g *GCS) SignedDownloadURL(_ context.Context, path string, now time.Time) (SignedDownload, error) {
	exp := now.UTC().Add(DownloadURLTTL)
	signedURL, err := g.client.Bucket(g.bucket).SignedURL(path, &gcs.SignedURLOptions{
		Scheme:  gcs.SigningSchemeV4,
		Method:  http.MethodGet,
		Expires: exp,
	})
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
