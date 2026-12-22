package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

func TestLocalStorage_UploadStatDownloadExpiryAndDelete(t *testing.T) {
	t.Parallel()

	clk := clock.NewFake(time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC))
	store, err := storage.NewLocal(t.TempDir(), "", clk)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	srv := httptest.NewServer(store.Handler())
	t.Cleanup(srv.Close)
	store.SetBaseURL(srv.URL)

	ctx := context.Background()
	objPath := "videos/link-1/vid-1.mp4"
	payload := []byte("fake-mp4-binary-payload-1234567890")

	if _, err := store.Stat(ctx, objPath); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Stat before upload = %v, want ErrNotFound", err)
	}

	up, err := store.SignedUploadURL(ctx, objPath, "video/mp4", int64(len(payload)), clk.Now())
	if err != nil {
		t.Fatalf("SignedUploadURL: %v", err)
	}

	req, _ := http.NewRequest(up.Method, up.URL, bytes.NewReader(payload))
	for k, v := range up.Headers {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT upload: err=%v status=%v", err, resp)
	}
	resp.Body.Close()

	info, err := store.Stat(ctx, objPath)
	if err != nil || info.SizeBytes != int64(len(payload)) {
		t.Fatalf("Stat after upload = (%+v, %v)", info, err)
	}

	dl, err := store.SignedDownloadURL(ctx, objPath, clk.Now())
	if err != nil {
		t.Fatalf("SignedDownloadURL: %v", err)
	}
	getResp, err := srv.Client().Get(dl.URL)
	if err != nil || getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET download: err=%v status=%v", err, getResp)
	}
	got, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("downloaded bytes mismatch: got %q, want %q", got, payload)
	}

	// Expired download URL rejected with 403.
	clk.Advance(storage.DownloadURLTTL + time.Minute)
	expResp, err := srv.Client().Get(dl.URL)
	if err != nil || expResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on expired URL, got err=%v status=%v", err, expResp)
	}
	expResp.Body.Close()

	// Delete removes object and is idempotent.
	if err := store.Delete(ctx, objPath); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := store.Delete(ctx, objPath); err != nil {
		t.Fatalf("second Delete should be idempotent: %v", err)
	}
	if _, err := store.Stat(ctx, objPath); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Stat after delete = %v, want ErrNotFound", err)
	}
}
