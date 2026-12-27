package storage_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	gcs "cloud.google.com/go/storage"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

func TestGCS_SignedUploadAndDownload_PreservesStoredContentType_R_V1(t *testing.T) {
	t.Parallel()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate test rsa key: %v", err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal test key: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})

	bucket := "spotter-test-videos"
	store := storage.NewGCSWithSigner(bucket, func(object string, opts *gcs.SignedURLOptions) (string, error) {
		copyOpts := *opts
		copyOpts.GoogleAccessID = "spotter-api@spotter-test.iam.gserviceaccount.com"
		copyOpts.PrivateKey = pemBytes
		return gcs.SignedURL(bucket, object, &copyOpts)
	})

	now := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()

	cases := []struct {
		name        string
		objectPath  string
		contentType string
	}{
		{name: "mp4", objectPath: "videos/link-1/vid-1.mp4", contentType: "video/mp4"},
		{name: "quicktime_mov", objectPath: "videos/link-1/vid-2.mov", contentType: "video/quicktime"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			up, err := store.SignedUploadURL(ctx, tc.objectPath, tc.contentType, 1024, now)
			if err != nil {
				t.Fatalf("SignedUploadURL: %v", err)
			}
			if up.Method != http.MethodPost {
				t.Fatalf("upload method = %q, want POST", up.Method)
			}
			if got := up.Headers["Content-Type"]; got != tc.contentType {
				t.Fatalf("upload Content-Type header = %q, want %q", got, tc.contentType)
			}
			if got := up.Headers["x-goog-resumable"]; got != "start" {
				t.Fatalf("upload x-goog-resumable header = %q, want start", got)
			}
			upParsed, err := url.Parse(up.URL)
			if err != nil {
				t.Fatalf("parse upload URL: %v", err)
			}
			if !strings.HasSuffix(upParsed.Path, "/"+tc.objectPath) {
				t.Fatalf("upload URL path = %q, want suffix /%s", upParsed.Path, tc.objectPath)
			}
			signedHeaders := upParsed.Query().Get("X-Goog-SignedHeaders")
			if !strings.Contains(signedHeaders, "content-type") {
				t.Fatalf("upload X-Goog-SignedHeaders = %q, want content-type included", signedHeaders)
			}
			if !strings.Contains(signedHeaders, "x-goog-resumable") {
				t.Fatalf("upload X-Goog-SignedHeaders = %q, want x-goog-resumable included", signedHeaders)
			}

			dl, err := store.SignedDownloadURL(ctx, tc.objectPath, tc.contentType, now)
			if err != nil {
				t.Fatalf("SignedDownloadURL: %v", err)
			}
			dlParsed, err := url.Parse(dl.URL)
			if err != nil {
				t.Fatalf("parse download URL: %v", err)
			}
			if alg := dlParsed.Query().Get("X-Goog-Algorithm"); alg != "GOOG4-RSA-SHA256" {
				t.Fatalf("download X-Goog-Algorithm = %q, want GOOG4-RSA-SHA256", alg)
			}
			if gotCT := dlParsed.Query().Get("response-content-type"); gotCT != tc.contentType {
				t.Fatalf("download response-content-type = %q, want %q", gotCT, tc.contentType)
			}
		})
	}

	// R-IM1 / R-IM3: single-PUT upload and hourly-cached GET URLs.
	t.Run("image_single_put_and_hourly_cached_get", func(t *testing.T) {
		up, err := store.SignedSinglePutURL(ctx, "images/incoming/img-1", "image/jpeg", 2048, now)
		if err != nil {
			t.Fatalf("SignedSinglePutURL: %v", err)
		}
		if up.Method != http.MethodPut || up.Headers["Content-Type"] != "image/jpeg" {
			t.Fatalf("unexpected single put upload: %+v", up)
		}

		t1 := time.Date(2026, 5, 10, 14, 5, 0, 0, time.UTC)
		t2 := time.Date(2026, 5, 10, 14, 55, 0, 0, time.UTC)
		start1, exp1 := t1.Truncate(time.Hour), t1.Truncate(time.Hour).Add(2*time.Hour)
		start2, exp2 := t2.Truncate(time.Hour), t2.Truncate(time.Hour).Add(2*time.Hour)
		dl1, err := store.SignedDownloadURLWithWindow(ctx, "images/img-1.jpg", "image/jpeg", start1, exp1)
		if err != nil {
			t.Fatalf("SignedDownloadURLWithWindow 1: %v", err)
		}
		dl2, err := store.SignedDownloadURLWithWindow(ctx, "images/img-1.jpg", "image/jpeg", start2, exp2)
		if err != nil {
			t.Fatalf("SignedDownloadURLWithWindow 2: %v", err)
		}
		if dl1.URL != dl2.URL {
			t.Fatalf("R-IM3: expected byte-identical GCS signed URLs within same hour:\n1: %s\n2: %s", dl1.URL, dl2.URL)
		}
	})
}
