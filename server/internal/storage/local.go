package storage

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
)

const maxLocalUploadBytes = 524288000 // 500 MiB (R-V1)

// Local implements Store on local disk with signed /dev-storage/ HTTP endpoints for local & test envs.
type Local struct {
	rootDir string
	baseURL string
	clock   clock.Clock
	secret  []byte
}

// NewLocal creates a Local storage backend rooted at rootDir, signing URLs against baseURL.
func NewLocal(rootDir, baseURL string, clk clock.Clock) (*Local, error) {
	if strings.TrimSpace(rootDir) == "" {
		dir, err := os.MkdirTemp("", "spotter-dev-storage-*")
		if err != nil {
			return nil, fmt.Errorf("create temp storage dir: %w", err)
		}
		rootDir = dir
	} else if err := os.MkdirAll(rootDir, 0o750); err != nil {
		return nil, fmt.Errorf("create storage dir %s: %w", rootDir, err)
	}
	if clk == nil {
		clk = clock.Real{}
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate storage signing secret: %w", err)
	}
	return &Local{
		rootDir: rootDir,
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		clock:   clk,
		secret:  secret,
	}, nil
}

// SetBaseURL updates the public base URL used in generated /dev-storage/ URLs (useful for httptest).
func (l *Local) SetBaseURL(baseURL string) {
	l.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

// SignedUploadURL returns a signed PUT URL under /dev-storage/ valid for UploadURLTTL (1h).
func (l *Local) SignedUploadURL(_ context.Context, objectPath, contentType string, _ int64, now time.Time) (SignedUpload, error) {
	clean, err := cleanObjectPath(objectPath)
	if err != nil {
		return SignedUpload{}, err
	}
	exp := now.UTC().Add(UploadURLTTL)
	return SignedUpload{
		URL:    l.signedURL("put", clean, "", exp),
		Method: http.MethodPut,
		Headers: map[string]string{
			"Content-Type": contentType,
		},
		ExpiresAt: exp,
	}, nil
}

// SignedSinglePutURL returns a signed single-PUT URL under /dev-storage/ valid for UploadURLTTL (1h, R-IM1).
func (l *Local) SignedSinglePutURL(ctx context.Context, objectPath, contentType string, sizeBytes int64, now time.Time) (SignedUpload, error) {
	return l.SignedUploadURL(ctx, objectPath, contentType, sizeBytes, now)
}

// SignedDownloadURL returns a signed GET URL under /dev-storage/ valid for DownloadURLTTL (15m).
// The stored contentType is HMAC-signed into the URL so downloads always serve the recorded Content-Type (R-V1).
func (l *Local) SignedDownloadURL(ctx context.Context, objectPath, contentType string, now time.Time) (SignedDownload, error) {
	return l.SignedDownloadURLWithWindow(ctx, objectPath, contentType, now.UTC(), now.UTC().Add(DownloadURLTTL))
}

// SignedDownloadURLWithWindow returns a signed GET URL with an explicit expiry timestamp (R-IM3).
func (l *Local) SignedDownloadURLWithWindow(_ context.Context, objectPath, contentType string, _, expiresAt time.Time) (SignedDownload, error) {
	clean, err := cleanObjectPath(objectPath)
	if err != nil {
		return SignedDownload{}, err
	}
	exp := expiresAt.UTC()
	return SignedDownload{
		URL:       l.signedURL("get", clean, strings.TrimSpace(contentType), exp),
		ExpiresAt: exp,
	}, nil
}

// Read reads up to maxBytes bytes of an object from local disk (R-IM2).
func (l *Local) Read(_ context.Context, objectPath string, maxBytes int64) ([]byte, error) {
	full, err := l.diskPath(objectPath)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("open local object: %w", err)
	}
	defer f.Close()
	if maxBytes > 0 {
		return io.ReadAll(io.LimitReader(f, maxBytes+1))
	}
	return io.ReadAll(f)
}

// Write atomically writes bytes to objectPath on local disk (R-IM2).
func (l *Local) Write(_ context.Context, objectPath, _ string, data []byte) error {
	full, err := l.diskPath(objectPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write local object: %w", err)
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commit local object: %w", err)
	}
	return nil
}

// Stat checks that objectPath exists on disk and returns its byte size.
func (l *Local) Stat(_ context.Context, objectPath string) (ObjectInfo, error) {
	full, err := l.diskPath(objectPath)
	if err != nil {
		return ObjectInfo{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ObjectInfo{}, ErrNotFound
		}
		return ObjectInfo{}, fmt.Errorf("stat local object: %w", err)
	}
	return ObjectInfo{
		SizeBytes:   info.Size(),
		ContentType: contentTypeForPath(objectPath),
	}, nil
}

// Delete removes objectPath from local disk if it exists.
func (l *Local) Delete(_ context.Context, objectPath string) error {
	full, err := l.diskPath(objectPath)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete local object: %w", err)
	}
	return nil
}

// Handler serves PUT and GET requests under /dev-storage/{objectPath} verified by HMAC + expiry.
func (l *Local) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawPath := strings.TrimPrefix(r.URL.Path, "/dev-storage/")
		clean, err := cleanObjectPath(rawPath)
		if err != nil {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}

		q := r.URL.Query()
		op := q.Get("op")
		expStr := q.Get("exp")
		sig := q.Get("sig")
		ct := strings.TrimSpace(q.Get("ct"))

		expUnix, err := strconv.ParseInt(expStr, 10, 64)
		if err != nil || sig == "" {
			http.Error(w, "invalid signature", http.StatusForbidden)
			return
		}
		if l.clock.Now().UTC().Unix() > expUnix {
			http.Error(w, "signed url expired", http.StatusForbidden)
			return
		}

		var wantOp string
		switch r.Method {
		case http.MethodPut:
			wantOp = "put"
		case http.MethodGet, http.MethodHead:
			wantOp = "get"
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if op != wantOp || !hmac.Equal([]byte(sig), []byte(l.sign(op, clean, ct, expUnix))) {
			http.Error(w, "invalid signature", http.StatusForbidden)
			return
		}

		full, err := l.diskPath(clean)
		if err != nil {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}

		switch r.Method {
		case http.MethodPut:
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				http.Error(w, "storage error", http.StatusInternalServerError)
				return
			}
			tmp := full + ".tmp"
			f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				http.Error(w, "storage error", http.StatusInternalServerError)
				return
			}
			limited := io.LimitReader(r.Body, maxLocalUploadBytes+1)
			n, copyErr := io.Copy(f, limited)
			closeErr := f.Close()
			if copyErr != nil || closeErr != nil {
				_ = os.Remove(tmp)
				http.Error(w, "upload failed", http.StatusInternalServerError)
				return
			}
			if n > maxLocalUploadBytes {
				_ = os.Remove(tmp)
				http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
				return
			}
			if err := os.Rename(tmp, full); err != nil {
				_ = os.Remove(tmp)
				http.Error(w, "storage commit failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodGet, http.MethodHead:
			f, err := os.Open(full)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					http.Error(w, "not found", http.StatusNotFound)
					return
				}
				http.Error(w, "storage error", http.StatusInternalServerError)
				return
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				http.Error(w, "storage error", http.StatusInternalServerError)
				return
			}
			if ct == "" {
				ct = contentTypeForPath(clean)
			}
			w.Header().Set("Content-Type", ct)
			http.ServeContent(w, r, path.Base(clean), info.ModTime(), f)
		}
	})
}

func (l *Local) signedURL(op, cleanPath, contentType string, exp time.Time) string {
	expUnix := exp.UTC().Unix()
	sig := l.sign(op, cleanPath, contentType, expUnix)
	q := url.Values{}
	q.Set("op", op)
	if contentType != "" {
		q.Set("ct", contentType)
	}
	q.Set("exp", strconv.FormatInt(expUnix, 10))
	q.Set("sig", sig)
	return fmt.Sprintf("%s/dev-storage/%s?%s", l.baseURL, cleanPath, q.Encode())
}

func (l *Local) sign(op, cleanPath, contentType string, expUnix int64) string {
	mac := hmac.New(sha256.New, l.secret)
	fmt.Fprintf(mac, "%s|%s|%s|%d", op, cleanPath, contentType, expUnix)
	return hex.EncodeToString(mac.Sum(nil))
}

func (l *Local) diskPath(objectPath string) (string, error) {
	clean, err := cleanObjectPath(objectPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(l.rootDir, filepath.FromSlash(clean)), nil
}

func contentTypeForPath(objectPath string) string {
	switch strings.ToLower(path.Ext(strings.TrimSpace(objectPath))) {
	case ".mov":
		return "video/quicktime"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "video/mp4"
	}
}

func cleanObjectPath(raw string) (string, error) {
	p := path.Clean("/" + strings.TrimSpace(raw))
	p = strings.TrimPrefix(p, "/")
	if p == "" || p == "." || strings.Contains(p, "..") {
		return "", fmt.Errorf("invalid storage object path %q", raw)
	}
	return p, nil
}
