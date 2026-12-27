package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	gcs "cloud.google.com/go/storage"
)

// GCS implements Store backed by a private Google Cloud Storage bucket with V4 signed URLs.
type GCS struct {
	client  *gcs.Client
	bucket  string
	signURL func(object string, opts *gcs.SignedURLOptions) (string, error)

	urlCacheMu sync.RWMutex
	urlCache   map[string]SignedDownload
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

// SignedSinglePutURL generates a V4 signed single-PUT URL for uploading an image (R-IM1).
func (g *GCS) SignedSinglePutURL(_ context.Context, path, contentType string, _ int64, now time.Time) (SignedUpload, error) {
	exp := now.UTC().Add(UploadURLTTL)
	signedURL, err := g.signURL(path, &gcs.SignedURLOptions{
		Scheme:      gcs.SigningSchemeV4,
		Method:      http.MethodPut,
		ContentType: contentType,
		Expires:     exp,
	})
	if err != nil {
		return SignedUpload{}, fmt.Errorf("sign gcs put url: %w", err)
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

// SignedDownloadURL generates a V4 signed GET URL valid for DownloadURLTTL (15m, R-V4)
// and pins response-content-type to the stored Content-Type (R-V1).
func (g *GCS) SignedDownloadURL(ctx context.Context, path, contentType string, now time.Time) (SignedDownload, error) {
	return g.SignedDownloadURLWithWindow(ctx, path, contentType, time.Time{}, now.UTC().Add(DownloadURLTTL))
}

// SignedDownloadURLWithWindow generates a V4 signed GET URL with an explicit expiresAt (R-IM3).
// When startTime is non-zero (hourly-windowed image URLs), signed URLs are cached per (path, ct, expiresAt)
// so callers within the same hour receive the exact same URL for browser caching and avoid redundant IAM signBlob RPCs.
func (g *GCS) SignedDownloadURLWithWindow(_ context.Context, path, contentType string, startTime, expiresAt time.Time) (SignedDownload, error) {
	exp := expiresAt.UTC()
	ct := strings.TrimSpace(contentType)
	cacheable := !startTime.IsZero()
	cacheKey := ""
	if cacheable {
		cacheKey = fmt.Sprintf("%s|%s|%d", path, ct, exp.Unix())
		g.urlCacheMu.RLock()
		cached, ok := g.urlCache[cacheKey]
		g.urlCacheMu.RUnlock()
		if ok {
			return cached, nil
		}
	}

	opts := &gcs.SignedURLOptions{
		Scheme:  gcs.SigningSchemeV4,
		Method:  http.MethodGet,
		Expires: exp,
	}
	if ct != "" {
		opts.QueryParameters = url.Values{
			"response-content-type": []string{ct},
		}
	}
	signedURL, err := g.signURL(path, opts)
	if err != nil {
		return SignedDownload{}, fmt.Errorf("sign gcs download url: %w", err)
	}
	dl := SignedDownload{
		URL:       signedURL,
		ExpiresAt: exp,
	}
	if cacheable {
		g.urlCacheMu.Lock()
		if g.urlCache == nil {
			g.urlCache = make(map[string]SignedDownload)
		}
		if len(g.urlCache) > 2048 {
			g.urlCache = make(map[string]SignedDownload)
		}
		g.urlCache[cacheKey] = dl
		g.urlCacheMu.Unlock()
	}
	return dl, nil
}

// Stat inspects the GCS object metadata (R-V2, R-IM2).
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

// Read downloads up to maxBytes of an object from GCS (R-IM2).
func (g *GCS) Read(ctx context.Context, path string, maxBytes int64) ([]byte, error) {
	rc, err := g.client.Bucket(g.bucket).Object(path).NewReader(ctx)
	if err != nil {
		if errors.Is(err, gcs.ErrObjectNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read gcs object: %w", err)
	}
	defer rc.Close()
	if maxBytes > 0 {
		return io.ReadAll(io.LimitReader(rc, maxBytes+1))
	}
	return io.ReadAll(rc)
}

// Write uploads bytes to GCS with the specified contentType (R-IM2).
func (g *GCS) Write(ctx context.Context, path, contentType string, data []byte) error {
	w := g.client.Bucket(g.bucket).Object(path).NewWriter(ctx)
	w.ContentType = contentType
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return fmt.Errorf("write gcs object: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("close gcs writer: %w", err)
	}
	return nil
}

// Delete removes the GCS object; missing objects are treated as already deleted (R-V7, R-IM2).
func (g *GCS) Delete(ctx context.Context, path string) error {
	err := g.client.Bucket(g.bucket).Object(path).Delete(ctx)
	if err != nil && !errors.Is(err, gcs.ErrObjectNotExist) {
		return fmt.Errorf("delete gcs object: %w", err)
	}
	return nil
}
