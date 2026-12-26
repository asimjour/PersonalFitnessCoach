package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

	dl, err := store.SignedDownloadURL(ctx, objPath, "video/mp4", clk.Now())
	if err != nil {
		t.Fatalf("SignedDownloadURL: %v", err)
	}
	getResp, err := srv.Client().Get(dl.URL)
	if err != nil || getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET download: err=%v status=%v", err, getResp)
	}
	if ct := getResp.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Fatalf("GET .mp4 Content-Type = %q, want video/mp4", ct)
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

	// R-V1: .mov serves video/quicktime Content-Type.
	movPath := "videos/link-1/vid-2.mov"
	movUp, err := store.SignedUploadURL(ctx, movPath, "video/quicktime", int64(len(payload)), clk.Now())
	if err != nil {
		t.Fatalf("SignedUploadURL .mov: %v", err)
	}
	movReq, _ := http.NewRequest(movUp.Method, movUp.URL, bytes.NewReader(payload))
	movReq.Header.Set("Content-Type", "video/quicktime")
	movResp, err := srv.Client().Do(movReq)
	if err != nil || movResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT .mov: err=%v resp=%v", err, movResp)
	}
	movResp.Body.Close()
	movInfo, err := store.Stat(ctx, movPath)
	if err != nil || movInfo.ContentType != "video/quicktime" {
		t.Fatalf("Stat .mov = (%+v, %v)", movInfo, err)
	}
	movDL, err := store.SignedDownloadURL(ctx, movPath, "video/quicktime", clk.Now())
	if err != nil {
		t.Fatalf("SignedDownloadURL .mov: %v", err)
	}
	movGet, err := srv.Client().Get(movDL.URL)
	if err != nil || movGet.StatusCode != http.StatusOK || movGet.Header.Get("Content-Type") != "video/quicktime" {
		t.Fatalf("GET .mov: err=%v resp=%v", err, movGet)
	}
	movGet.Body.Close()

	// Tampering with signed ct query parameter is rejected with 403.
	tampered := strings.ReplaceAll(movDL.URL, "video%2Fquicktime", "text%2Fhtml")
	tamperedResp, err := srv.Client().Get(tampered)
	if err != nil || tamperedResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on tampered ct param, got err=%v resp=%v", err, tamperedResp)
	}
	tamperedResp.Body.Close()
}
