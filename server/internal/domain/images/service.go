package images

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

const (
	// MaxImageBytes is the 10 MB upload limit for images (R-IM1).
	MaxImageBytes int64 = 10 * 1024 * 1024
	// MaxImageDimension is the maximum width or height accepted before decoding (R-IM2).
	MaxImageDimension = 6000
	// PhotoMaxSide is the longest-side resize target for actor photos (R-IM2).
	PhotoMaxSide = 1024
	// ExerciseImageMaxSide is the longest-side resize target for exercise images (R-IM2).
	ExerciseImageMaxSide = 800
	// OutputJPEGQuality is the baseline JPEG re-encode quality (R-IM2).
	OutputJPEGQuality = 85
)

// Service implements the image upload, validation, re-encoding, and cached signing pipeline (R-IM1 to R-IM3).
type Service struct {
	pool  *pgxpool.Pool
	clock clock.Clock
	store storage.Store
}

// NewService constructs an images domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, store storage.Store) *Service {
	return &Service{
		pool:  pool,
		clock: clk,
		store: store,
	}
}

// CreateUploadInput holds client input for POST /v1/images (R-IM1).
type CreateUploadInput struct {
	ID          string
	Purpose     string
	ContentType string
	SizeBytes   int64
}

// ImageView is the public API representation of an image record.
type ImageView struct {
	ID        string    `json:"id"`
	Purpose   string    `json:"purpose"`
	Status    string    `json:"status"`
	Width     int32     `json:"width"`
	Height    int32     `json:"height"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateUploadResult is returned by POST /v1/images.
type CreateUploadResult struct {
	Image  ImageView            `json:"image"`
	Upload storage.SignedUpload `json:"upload"`
}

// HourlyWindow computes the start and expiry timestamps for hourly-cached image signed URLs (R-IM3).
// Expiry is rounded up to the next full hour plus one hour (Truncate(Hour) + 2h).
func HourlyWindow(now time.Time) (startTime, expiresAt time.Time) {
	hourStart := now.UTC().Truncate(time.Hour)
	return hourStart, hourStart.Add(2 * time.Hour)
}

// SignedImageURL returns the hourly-cached signed GET URL for images/<id>.jpg (R-IM3).
func SignedImageURL(ctx context.Context, store storage.Store, clk clock.Clock, imageID pgtype.UUID) string {
	if store == nil || !imageID.Valid {
		return ""
	}
	now := time.Now().UTC()
	if clk != nil {
		now = clk.Now().UTC()
	}
	start, exp := HourlyWindow(now)
	objectPath := finalPath(db.UUIDString(imageID))
	dl, err := store.SignedDownloadURLWithWindow(ctx, objectPath, "image/jpeg", start, exp)
	if err != nil {
		return ""
	}
	return dl.URL
}

// ResolveActorPhotoURL returns the hourly-cached signed URL when a custom photo is set,
// or falls back to the stored Firebase/Google photo_url otherwise (R-IM4).
func ResolveActorPhotoURL(ctx context.Context, store storage.Store, clk clock.Clock, photoImageID pgtype.UUID, photoCustom bool, fallbackURL string) string {
	if photoCustom && photoImageID.Valid {
		if u := SignedImageURL(ctx, store, clk, photoImageID); u != "" {
			return u
		}
	}
	return fallbackURL
}

func incomingPath(id string) string {
	return "images/incoming/" + id
}

func finalPath(id string) string {
	return "images/" + id + ".jpg"
}

func validatePurpose(raw string) (db.ImagePurpose, error) {
	switch db.ImagePurpose(strings.TrimSpace(raw)) {
	case db.ImagePurposeActorPhoto:
		return db.ImagePurposeActorPhoto, nil
	case db.ImagePurposeExerciseImage:
		return db.ImagePurposeExerciseImage, nil
	default:
		return "", domain.ValidationError("purpose", "must be 'actor_photo' or 'exercise_image'")
	}
}

func validateContentType(raw string) (string, error) {
	ct := strings.ToLower(strings.TrimSpace(raw))
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
		return ct, nil
	default:
		return "", domain.ValidationError("content_type", "must be 'image/jpeg', 'image/png', or 'image/webp'")
	}
}

// CreateUpload creates a pending image record and returns a signed single-PUT upload URL (R-IM1, R-I1).
func (s *Service) CreateUpload(ctx context.Context, caller db.Actor, in CreateUploadInput) (CreateUploadResult, bool, error) {
	if s.store == nil {
		return CreateUploadResult{}, false, fmt.Errorf("image storage not configured")
	}
	imageID, err := db.ParseUUID(in.ID)
	if err != nil {
		return CreateUploadResult{}, false, domain.ValidationError("id", "must be a valid UUID")
	}
	purpose, err := validatePurpose(in.Purpose)
	if err != nil {
		return CreateUploadResult{}, false, err
	}
	contentType, err := validateContentType(in.ContentType)
	if err != nil {
		return CreateUploadResult{}, false, err
	}
	if in.SizeBytes <= 0 || in.SizeBytes > MaxImageBytes {
		return CreateUploadResult{}, false, domain.ValidationError("size_bytes", "must be between 1 and 10485760 bytes (10 MB)")
	}

	now := s.clock.Now().UTC()
	q := db.New(s.pool)
	inPath := incomingPath(db.UUIDString(imageID))

	existing, err := q.GetImageByID(ctx, imageID)
	if err == nil {
		if existing.OwnerID != caller.ID {
			return CreateUploadResult{}, false, fmt.Errorf("%w: image id already exists", domain.ErrConflict)
		}
		if existing.Purpose != purpose || existing.ContentType != contentType || existing.SizeBytes != in.SizeBytes {
			return CreateUploadResult{}, false, fmt.Errorf("%w: idempotency mismatch for image %s", domain.ErrConflict, in.ID)
		}
		upload, err := s.store.SignedSinglePutURL(ctx, existing.IncomingPath, existing.ContentType, existing.SizeBytes, now)
		if err != nil {
			return CreateUploadResult{}, false, fmt.Errorf("sign image upload url: %w", err)
		}
		return CreateUploadResult{
			Image:  s.toView(ctx, existing),
			Upload: upload,
		}, false, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CreateUploadResult{}, false, fmt.Errorf("check existing image: %w", err)
	}

	created, err := q.CreateImage(ctx, db.CreateImageParams{
		ID:           imageID,
		OwnerID:      caller.ID,
		Purpose:      purpose,
		ContentType:  contentType,
		SizeBytes:    in.SizeBytes,
		IncomingPath: inPath,
		CreatedAt:    db.Timestamptz(now),
	})
	if err != nil {
		return CreateUploadResult{}, false, fmt.Errorf("create image record: %w", err)
	}

	upload, err := s.store.SignedSinglePutURL(ctx, created.IncomingPath, created.ContentType, created.SizeBytes, now)
	if err != nil {
		return CreateUploadResult{}, false, fmt.Errorf("sign image upload url: %w", err)
	}
	return CreateUploadResult{
		Image:  s.toView(ctx, created),
		Upload: upload,
	}, true, nil
}

// CompleteUpload verifies the uploaded object, decodes & validates it, resizes and re-encodes as
// baseline JPEG quality 85 (stripping all EXIF/GPS metadata), writes images/<id>.jpg, deletes the
// incoming object, and marks the image ready (R-IM2, R-IM3).
func (s *Service) CompleteUpload(ctx context.Context, caller db.Actor, imageIDStr string) (ImageView, error) {
	if s.store == nil {
		return ImageView{}, fmt.Errorf("image storage not configured")
	}
	imageID, err := db.ParseUUID(imageIDStr)
	if err != nil {
		return ImageView{}, domain.ErrNotFound
	}

	q := db.New(s.pool)
	img, err := q.GetImageByID(ctx, imageID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ImageView{}, domain.ErrNotFound
		}
		return ImageView{}, fmt.Errorf("load image: %w", err)
	}
	if img.OwnerID != caller.ID && caller.Role != db.ActorRoleAdmin {
		return ImageView{}, domain.ErrNotFound
	}
	if img.Status == db.ImageStatusReady {
		return s.toView(ctx, img), nil
	}
	if img.Status == db.ImageStatusFailed {
		return ImageView{}, domain.ValidationError("image", "upload already failed; create a new image upload")
	}

	now := s.clock.Now().UTC()
	info, err := s.store.Stat(ctx, img.IncomingPath)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return ImageView{}, domain.ValidationError("upload", "incoming image object has not been uploaded")
		}
		return ImageView{}, fmt.Errorf("stat incoming image: %w", err)
	}
	if info.SizeBytes != img.SizeBytes {
		return ImageView{}, domain.ValidationErrorf("size_bytes", "uploaded size %d does not match declared size %d", info.SizeBytes, img.SizeBytes)
	}

	raw, err := s.store.Read(ctx, img.IncomingPath, MaxImageBytes)
	if err != nil {
		return ImageView{}, fmt.Errorf("read incoming image: %w", err)
	}
	if int64(len(raw)) > MaxImageBytes {
		_ = s.store.Delete(ctx, img.IncomingPath)
		_, _ = q.MarkImageFailed(ctx, db.MarkImageFailedParams{ID: img.ID, UpdatedAt: db.Timestamptz(now)})
		return ImageView{}, domain.ValidationError("size_bytes", "image exceeds 10 MB limit")
	}

	// Decode config first to verify format and reject > 6000x6000 before allocating pixel buffers.
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		_ = s.store.Delete(ctx, img.IncomingPath)
		_, _ = q.MarkImageFailed(ctx, db.MarkImageFailedParams{ID: img.ID, UpdatedAt: db.Timestamptz(now)})
		return ImageView{}, domain.ValidationError("file", "uploaded file must be a valid JPEG, PNG, or WebP image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImageDimension || cfg.Height > MaxImageDimension {
		_ = s.store.Delete(ctx, img.IncomingPath)
		_, _ = q.MarkImageFailed(ctx, db.MarkImageFailedParams{ID: img.ID, UpdatedAt: db.Timestamptz(now)})
		return ImageView{}, domain.ValidationErrorf("dimensions", "image dimensions %dx%d exceed maximum %dx%d", cfg.Width, cfg.Height, MaxImageDimension, MaxImageDimension)
	}

	decoded, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		_ = s.store.Delete(ctx, img.IncomingPath)
		_, _ = q.MarkImageFailed(ctx, db.MarkImageFailedParams{ID: img.ID, UpdatedAt: db.Timestamptz(now)})
		return ImageView{}, domain.ValidationError("file", "failed to decode uploaded image")
	}

	maxSide := PhotoMaxSide
	if img.Purpose == db.ImagePurposeExerciseImage {
		maxSide = ExerciseImageMaxSide
	}
	processed := resizeLongestSide(decoded, maxSide)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, processed, &jpeg.Options{Quality: OutputJPEGQuality}); err != nil {
		return ImageView{}, fmt.Errorf("encode processed jpeg: %w", err)
	}

	outPath := finalPath(db.UUIDString(img.ID))
	if err := s.store.Write(ctx, outPath, "image/jpeg", buf.Bytes()); err != nil {
		return ImageView{}, fmt.Errorf("write processed image: %w", err)
	}
	_ = s.store.Delete(ctx, img.IncomingPath)

	bounds := processed.Bounds()
	ready, err := q.MarkImageReady(ctx, db.MarkImageReadyParams{
		ID:          img.ID,
		StoragePath: outPath,
		Width:       int32(bounds.Dx()),
		Height:      int32(bounds.Dy()),
		SizeBytes:   int64(buf.Len()),
		UpdatedAt:   db.Timestamptz(now),
	})
	if err != nil {
		return ImageView{}, fmt.Errorf("mark image ready: %w", err)
	}
	return s.toView(ctx, ready), nil
}

func resizeLongestSide(src image.Image, maxSide int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxSide && h <= maxSide {
		// Copy onto an opaque RGBA canvas so PNG/WebP transparency flattens cleanly onto white before JPEG encoding.
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		fillWhite(dst)
		xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Over)
		return dst
	}
	var newW, newH int
	if w >= h {
		newW = maxSide
		newH = max(1, int(math.Round(float64(h)*float64(maxSide)/float64(w))))
	} else {
		newH = maxSide
		newW = max(1, int(math.Round(float64(w)*float64(maxSide)/float64(h))))
	}
	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	fillWhite(dst)
	scaled := image.NewRGBA(image.Rect(0, 0, newW, newH))
	xdraw.BiLinear.Scale(scaled, scaled.Bounds(), src, b, xdraw.Src, nil)
	xdraw.Draw(dst, dst.Bounds(), scaled, image.Point{}, xdraw.Over)
	return dst
}

func fillWhite(dst *image.RGBA) {
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i] = 255
		dst.Pix[i+1] = 255
		dst.Pix[i+2] = 255
		dst.Pix[i+3] = 255
	}
}

func (s *Service) toView(ctx context.Context, img db.Image) ImageView {
	url := ""
	if img.Status == db.ImageStatusReady {
		url = SignedImageURL(ctx, s.store, s.clock, img.ID)
	}
	return ImageView{
		ID:        db.UUIDString(img.ID),
		Purpose:   string(img.Purpose),
		Status:    string(img.Status),
		Width:     img.Width,
		Height:    img.Height,
		URL:       url,
		CreatedAt: img.CreatedAt.Time.UTC(),
	}
}

// ResolveExerciseImageURL resolves an exercise's image URL (R-EX3):
// if a custom uploaded image_image_id is set and store is wired, returns its hourly-cached signed GET URL;
// otherwise returns the static shared-library image_path (or "" when none).
func ResolveExerciseImageURL(ctx context.Context, store storage.Store, clk clock.Clock, imageID pgtype.UUID, imagePath string) string {
	if imageID.Valid && store != nil {
		if u := SignedImageURL(ctx, store, clk, imageID); u != "" {
			return u
		}
	}
	return imagePath
}
