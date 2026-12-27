package httpapi_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func makeJPEGWithEXIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 180, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	orig := raw.Bytes()
	if len(orig) < 2 || orig[0] != 0xFF || orig[1] != 0xD8 {
		t.Fatalf("unexpected jpeg header")
	}
	// Inject an APP1 EXIF segment (0xFF 0xE1) with fake GPS payload right after SOI (0xFF 0xD8).
	exifPayload := []byte("Exif\x00\x00FAKE_GPS_LAT_37.7749_LON_-122.4194")
	var out bytes.Buffer
	out.Write(orig[:2])
	out.Write([]byte{0xFF, 0xE1})
	var segLen [2]byte
	binary.BigEndian.PutUint16(segLen[:], uint16(len(exifPayload)+2))
	out.Write(segLen[:])
	out.Write(exifPayload)
	out.Write(orig[2:])
	return out.Bytes()
}

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: 40, G: 140, B: 220, A: 200})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func hasJPEGAPP1Marker(data []byte) bool {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return false
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			break
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // SOS or EOI
			break
		}
		if marker == 0xE1 {
			return true
		}
		segLen := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if segLen < 2 {
			break
		}
		i += 2 + segLen
	}
	return false
}

func uploadImageViaAPI(t *testing.T, api *testkit.API, actor testkit.TestActor, purpose, contentType string, payload []byte) (id string, url string, w, h int32) {
	t.Helper()
	imgID := uuid.NewString()
	resp := api.DoAs(actor, http.MethodPost, "/v1/images", map[string]any{
		"id":           imgID,
		"purpose":      purpose,
		"content_type": contentType,
		"size_bytes":   len(payload),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/images: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	var created struct {
		Upload struct {
			URL     string            `json:"url"`
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
		} `json:"upload"`
	}
	resp.DecodeJSON(t, &created)
	if created.Upload.Method != http.MethodPut {
		t.Fatalf("expected PUT upload method, got %s", created.Upload.Method)
	}

	req, err := http.NewRequest(created.Upload.Method, created.Upload.URL, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new upload req: %v", err)
	}
	for k, v := range created.Upload.Headers {
		req.Header.Set(k, v)
	}
	upResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT upload: %v", err)
	}
	_ = upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT upload status: %d", upResp.StatusCode)
	}

	compResp := api.DoAs(actor, http.MethodPost, "/v1/images/"+imgID+"/complete", nil)
	if compResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /v1/images/{id}/complete: %d (%s)", compResp.StatusCode, string(compResp.Body))
	}
	var done struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Width  int32  `json:"width"`
		Height int32  `json:"height"`
		URL    string `json:"url"`
	}
	compResp.DecodeJSON(t, &done)
	if done.Status != "ready" || done.URL == "" {
		t.Fatalf("expected ready image with url, got %+v", done)
	}
	return done.ID, done.URL, done.Width, done.Height
}

// TestW9ImagePipelineValidationEXIFAndCaching verifies R-IM1, R-IM2, R-IM3, and R-V7 isolation.
func TestW9ImagePipelineValidationEXIFAndCaching(t *testing.T) {
	t.Parallel()
	api := testkit.NewAPI(t)

	coach := api.HumanCoach("w9-img-coach")
	member := api.ClientActor("w9-img-member")

	// R-IM1: reject SVG and > 10 MB files.
	resp := api.DoAs(coach, http.MethodPost, "/v1/images", map[string]any{
		"id":           uuid.NewString(),
		"purpose":      "actor_photo",
		"content_type": "image/svg+xml",
		"size_bytes":   120,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-IM1: expected 400 for SVG, got %d", resp.StatusCode)
	}

	resp = api.DoAs(coach, http.MethodPost, "/v1/images", map[string]any{
		"id":           uuid.NewString(),
		"purpose":      "actor_photo",
		"content_type": "image/jpeg",
		"size_bytes":   20 * 1024 * 1024,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-IM1: expected 400 for 20 MB image, got %d", resp.StatusCode)
	}

	// R-IM2: reject fake image bytes masquerading as image/jpeg.
	fakeID := uuid.NewString()
	fakeBytes := []byte("<html>not actually a jpeg</html>")
	resp = api.DoAs(coach, http.MethodPost, "/v1/images", map[string]any{
		"id":           fakeID,
		"purpose":      "actor_photo",
		"content_type": "image/jpeg",
		"size_bytes":   len(fakeBytes),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create fake image record: %d", resp.StatusCode)
	}
	var fakeCreated struct {
		Upload struct {
			URL string `json:"url"`
		} `json:"upload"`
	}
	resp.DecodeJSON(t, &fakeCreated)
	putReq, _ := http.NewRequest(http.MethodPut, fakeCreated.Upload.URL, bytes.NewReader(fakeBytes))
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("PUT fake image: %v", err)
	}
	_ = putResp.Body.Close()

	resp = api.DoAs(coach, http.MethodPost, "/v1/images/"+fakeID+"/complete", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-IM2: expected 400 for fake image bytes, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-IM2: JPEG with EXIF/GPS (1600x1200) gets resized to 1024x768 and EXIF stripped!
	rawWithEXIF := makeJPEGWithEXIF(t, 1600, 1200)
	if !hasJPEGAPP1Marker(rawWithEXIF) {
		t.Fatalf("test fixture must contain EXIF APP1 marker")
	}
	photoID, photoURL1, w, h := uploadImageViaAPI(t, api, coach, "actor_photo", "image/jpeg", rawWithEXIF)
	if w != 1024 || h != 768 {
		t.Fatalf("R-IM2: expected photo resized to 1024x768, got %dx%d", w, h)
	}

	dlResp, err := http.Get(photoURL1)
	if err != nil {
		t.Fatalf("GET processed image: %v", err)
	}
	processedBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK || dlResp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("unexpected download status=%d ct=%s", dlResp.StatusCode, dlResp.Header.Get("Content-Type"))
	}
	if hasJPEGAPP1Marker(processedBytes) || bytes.Contains(processedBytes, []byte("FAKE_GPS")) {
		t.Fatalf("R-IM2: EXIF/GPS metadata leaked into re-encoded JPEG")
	}

	// R-IM2: PNG with exercise_image purpose resizes to longest side 800 and converts to JPEG.
	pngBytes := makePNG(t, 1000, 500)
	_, _, exW, exH := uploadImageViaAPI(t, api, coach, "exercise_image", "image/png", pngBytes)
	if exW != 800 || exH != 400 {
		t.Fatalf("R-IM2: expected exercise image resized to 800x400, got %dx%d", exW, exH)
	}

	// R-IM3: Hourly-cached signed GET URL stays identical within the same hour.
	resp = api.DoAs(coach, http.MethodPut, "/v1/me/photo", map[string]any{"image_id": photoID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /v1/me/photo: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	var me1, me2 struct {
		Actor struct {
			PhotoURL string `json:"photo_url"`
		} `json:"actor"`
	}
	resp.DecodeJSON(t, &me1)
	api.Clock.Advance(5 * time.Minute)
	resp = api.DoAs(coach, http.MethodGet, "/v1/me", nil)
	resp.DecodeJSON(t, &me2)
	if me1.Actor.PhotoURL == "" || me1.Actor.PhotoURL != me2.Actor.PhotoURL {
		t.Fatalf("R-IM3: expected identical signed photo_url within the same hour:\n1: %s\n2: %s", me1.Actor.PhotoURL, me2.Actor.PhotoURL)
	}

	// R-V7 isolation: 180-day video retention tick MUST NOT touch images/.
	api.Clock.Advance(185 * 24 * time.Hour)
	tickReq, _ := http.NewRequest(http.MethodPost, api.Server.URL+"/internal/tick", nil)
	tickReq.Header.Set("X-Tick-Secret", "test-tick-secret")
	tickResp, err := http.DefaultClient.Do(tickReq)
	if err != nil {
		t.Fatalf("tick: %v", err)
	}
	_ = tickResp.Body.Close()
	if tickResp.StatusCode != http.StatusOK {
		t.Fatalf("tick status: %d", tickResp.StatusCode)
	}

	// Fetch a fresh signed URL after clock advance and verify images/<photoID>.jpg is still in storage!
	var meAfterTick struct {
		Actor struct {
			PhotoURL string `json:"photo_url"`
		} `json:"actor"`
	}
	resp = api.DoAs(coach, http.MethodGet, "/v1/me", nil)
	resp.DecodeJSON(t, &meAfterTick)
	afterResp, err := http.Get(meAfterTick.Actor.PhotoURL)
	if err != nil {
		t.Fatalf("GET image after 185d tick: %v", err)
	}
	_ = afterResp.Body.Close()
	if afterResp.StatusCode != http.StatusOK {
		t.Fatalf("R-V7 isolation failed: image missing after 185d video retention tick (status %d)", afterResp.StatusCode)
	}

	// Non-owner cannot complete someone else's image.
	otherID := uuid.NewString()
	api.DoAs(coach, http.MethodPost, "/v1/images", map[string]any{
		"id":           otherID,
		"purpose":      "actor_photo",
		"content_type": "image/jpeg",
		"size_bytes":   100,
	})
	resp = api.DoAs(member, http.MethodPost, "/v1/images/"+otherID+"/complete", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for non-owner completing image, got %d", resp.StatusCode)
	}
}

// TestW9PhotoCustomSignInPreservationAndCoachProfileVisibility verifies R-A3, R-IM4, and R-M6.
func TestW9PhotoCustomSignInPreservationAndCoachProfileVisibility(t *testing.T) {
	t.Parallel()
	api := testkit.NewAPI(t)

	admin := api.Admin()
	listedCoach := api.HumanCoach("w9-listed")
	unlistedCoach := api.HumanCoach("w9-unlisted")
	aiCoach := api.AICoach("Max-W9", &listedCoach)
	member := api.ClientActor("w9-member")

	// Set unlistedCoach accepting_clients=false.
	resp := api.DoAs(unlistedCoach, http.MethodPatch, "/v1/coach/profile", map[string]any{
		"accepting_clients": false,
		"bio":               "Private coach",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unlist coach: %d", resp.StatusCode)
	}

	// R-M6: member can read listedCoach and aiCoach (with supervisor_name), gets 404 for unlistedCoach.
	var aiProfile struct {
		ID             string  `json:"id"`
		Kind           string  `json:"kind"`
		SupervisorName *string `json:"supervisor_name"`
	}
	resp = api.DoAs(member, http.MethodGet, "/v1/coaches/"+aiCoach.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("R-M6: expected 200 for listed AI coach, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &aiProfile)
	if aiProfile.SupervisorName == nil || *aiProfile.SupervisorName == "" {
		t.Fatalf("R-M6: expected supervisor_name on AI coach profile, got %+v", aiProfile)
	}

	resp = api.DoAs(member, http.MethodGet, "/v1/coaches/"+unlistedCoach.ID, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-M6: expected 404 for unlisted non-current coach, got %d", resp.StatusCode)
	}

	// After member links to unlistedCoach via invitation, GET /v1/coaches/{id} succeeds (R-M6).
	var inv struct {
		Token string `json:"token"`
	}
	resp = api.DoAs(unlistedCoach, http.MethodPost, "/v1/invitations", nil)
	resp.DecodeJSON(t, &inv)
	resp = api.DoAs(member, http.MethodPost, "/v1/invitations/"+inv.Token+"/accept", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("accept invite: %d", resp.StatusCode)
	}
	resp = api.DoAs(member, http.MethodGet, "/v1/coaches/"+unlistedCoach.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("R-M6: expected 200 for member's own current unlisted coach, got %d", resp.StatusCode)
	}

	// R-A3 + R-IM4: Google photo updates while photo_custom=false, stays preserved when photo_custom=true,
	// and DELETE /v1/me/photo reverts to the Google photo.
	q := db.New(api.Pool)
	uid := pgUIDFor(t, api, listedCoach.ID)
	googlePhoto1 := "https://lh3.googleusercontent.com/photo-v1"
	googlePhoto2 := "https://lh3.googleusercontent.com/photo-v2"

	_, err := q.UpsertHumanActor(context.Background(), db.UpsertHumanActorParams{
		Role:        db.ActorRoleCoach,
		DisplayName: "Coach",
		Email:       "listed@example.com",
		PhotoUrl:    googlePhoto1,
		FirebaseUid: uid,
		CreatedAt:   db.Timestamptz(api.Clock.Now()),
	})
	if err != nil {
		t.Fatalf("upsert google photo 1: %v", err)
	}

	// Upload & assign custom photo for listedCoach.
	imgBytes := makePNG(t, 200, 200)
	photoID, signedURL, _, _ := uploadImageViaAPI(t, api, listedCoach, "actor_photo", "image/png", imgBytes)
	resp = api.DoAs(listedCoach, http.MethodPut, "/v1/me/photo", map[string]any{"image_id": photoID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /v1/me/photo: %d", resp.StatusCode)
	}

	// Re-login with a new Firebase photo_url MUST NOT overwrite custom photo (R-A3)!
	upserted, err := q.UpsertHumanActor(context.Background(), db.UpsertHumanActorParams{
		Role:        db.ActorRoleCoach,
		DisplayName: "Coach",
		Email:       "listed@example.com",
		PhotoUrl:    googlePhoto2,
		FirebaseUid: uid,
		CreatedAt:   db.Timestamptz(api.Clock.Now()),
	})
	if err != nil {
		t.Fatalf("upsert google photo 2: %v", err)
	}
	if !upserted.PhotoCustom || upserted.PhotoUrl != googlePhoto1 {
		t.Fatalf("R-A3 failed: expected photo_custom=true and preserved google photo %q, got custom=%v url=%q",
			googlePhoto1, upserted.PhotoCustom, upserted.PhotoUrl)
	}

	// GET /v1/coaches/{id} resolves to signed custom photo URL!
	var coachProf struct {
		PhotoURL string `json:"photo_url"`
	}
	resp = api.DoAs(member, http.MethodGet, "/v1/coaches/"+listedCoach.ID, nil)
	resp.DecodeJSON(t, &coachProf)
	if coachProf.PhotoURL != signedURL {
		t.Fatalf("R-IM4: expected resolved signed URL %q on GET /v1/coaches/{id}, got %q", signedURL, coachProf.PhotoURL)
	}

	// DELETE /v1/me/photo reverts to Google photo!
	var reverted struct {
		Actor struct {
			PhotoURL string `json:"photo_url"`
		} `json:"actor"`
	}
	resp = api.DoAs(listedCoach, http.MethodDelete, "/v1/me/photo", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /v1/me/photo: %d", resp.StatusCode)
	}
	resp.DecodeJSON(t, &reverted)
	if reverted.Actor.PhotoURL != googlePhoto1 {
		t.Fatalf("R-IM4: expected revert to %q, got %q", googlePhoto1, reverted.Actor.PhotoURL)
	}

	// Admin sets AI coach photo via PUT /v1/admin/actors/{id}/photo (R-IM4).
	aiPhotoID, aiSignedURL, _, _ := uploadImageViaAPI(t, api, admin, "actor_photo", "image/png", imgBytes)
	resp = api.DoAs(admin, http.MethodPut, "/v1/admin/actors/"+aiCoach.ID+"/photo", map[string]any{"image_id": aiPhotoID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /v1/admin/actors/{id}/photo: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	var aiActor struct {
		PhotoURL string `json:"photo_url"`
	}
	resp.DecodeJSON(t, &aiActor)
	if !strings.Contains(aiActor.PhotoURL, aiPhotoID) || aiActor.PhotoURL != aiSignedURL {
		t.Fatalf("expected AI coach photo_url=%q, got %q", aiSignedURL, aiActor.PhotoURL)
	}
}

func pgUIDFor(t *testing.T, api *testkit.API, actorIDStr string) pgtype.Text {
	t.Helper()
	id, err := db.ParseUUID(actorIDStr)
	if err != nil {
		t.Fatalf("parse uuid: %v", err)
	}
	a, err := db.New(api.Pool).GetActorByID(context.Background(), id)
	if err != nil {
		t.Fatalf("get actor: %v", err)
	}
	return a.FirebaseUid
}
