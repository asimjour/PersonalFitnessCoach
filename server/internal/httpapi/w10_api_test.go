package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/exercises"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestW10SharedExerciseCreditsAndAssets verifies R-EX1:
// every shared exercise that has an image has all five credit fields populated
// (image_path, image_author, image_license, image_license_url, image_source_url)
// and its committed JPEG exists under web/public/exercise-images/.
func TestW10SharedExerciseCreditsAndAssets(t *testing.T) {
	api := testkit.NewAPI(t)
	ctx := context.Background()

	rows, err := db.New(api.Pool).ListExercises(ctx, db.ListExercisesParams{Limit: 200})
	if err != nil {
		t.Fatalf("list shared exercises: %v", err)
	}
	if len(rows) != 60 {
		t.Fatalf("expected 60 seeded shared exercises, got %d", len(rows))
	}

	withImage := 0
	for _, ex := range rows {
		if ex.OwnerCoachID.Valid {
			continue
		}
		if ex.ImagePath == "" {
			continue
		}
		withImage++
		if !strings.HasPrefix(ex.ImagePath, "/exercise-images/") || !strings.HasSuffix(ex.ImagePath, ".jpg") {
			t.Errorf("exercise %q has unexpected image_path %q", ex.Name, ex.ImagePath)
		}
		if strings.TrimSpace(ex.ImageAuthor) == "" {
			t.Errorf("exercise %q missing image_author (R-EX1)", ex.Name)
		}
		if strings.TrimSpace(ex.ImageLicense) == "" {
			t.Errorf("exercise %q missing image_license (R-EX1)", ex.Name)
		}
		if !strings.HasPrefix(ex.ImageLicenseUrl, "https://creativecommons.org/") {
			t.Errorf("exercise %q has non-CC license_url %q (R-EX1)", ex.Name, ex.ImageLicenseUrl)
		}
		if !strings.HasPrefix(ex.ImageSourceUrl, "https://wger.de/") {
			t.Errorf("exercise %q has unexpected image_source_url %q (R-EX1)", ex.Name, ex.ImageSourceUrl)
		}
		// Verify the committed JPEG exists on disk (repo root is 3 levels above internal/httpapi).
		diskPath := filepath.Join("..", "..", "..", "web", "public", filepath.FromSlash(strings.TrimPrefix(ex.ImagePath, "/")))
		st, err := os.Stat(diskPath)
		if err != nil || st.Size() == 0 {
			t.Errorf("exercise %q image asset missing or empty at %s: err=%v", ex.Name, diskPath, err)
		}
	}
	if withImage < 30 {
		t.Fatalf("expected at least 30 shared exercises with wger images, got %d", withImage)
	}
}

// TestW10PatchExerciseImagePermissionsAndPropagation verifies R-EX2 and R-EX3:
// - Coach can upload an exercise_image and attach it to their own exercise via PATCH /v1/exercises/{id}
// - Coach gets 403 trying to patch a shared exercise or another coach's exercise
// - Admin can patch a shared exercise
// - PlanExercise.exercise inside sessions carries image_url and credit fields
func TestW10PatchExerciseImagePermissionsAndPropagation(t *testing.T) {
	api := testkit.NewAPI(t)

	admin := api.Admin()
	coach := api.HumanCoach("w10-coach")
	otherCoach := api.HumanCoach("w10-other-coach")
	client := api.ClientActor("w10-client")

	// Coach enables accepting clients and client picks coach.
	profRes := api.DoAs(coach, http.MethodPatch, "/v1/coach/profile", map[string]any{"accepting_clients": true})
	if profRes.StatusCode != http.StatusOK {
		t.Fatalf("patch coach profile: %d (%s)", profRes.StatusCode, string(profRes.Body))
	}
	linkRes := api.DoAs(client, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": coach.ID})
	if linkRes.StatusCode != http.StatusOK {
		t.Fatalf("pick coach: %d (%s)", linkRes.StatusCode, string(linkRes.Body))
	}
	var link struct {
		ID string `json:"id"`
	}
	linkRes.DecodeJSON(t, &link)

	// Find a shared exercise with a wger image (Back Squat).
	listRes := api.DoAs(coach, http.MethodGet, "/v1/exercises?q=Back+Squat", nil)
	if listRes.StatusCode != http.StatusOK {
		t.Fatalf("list exercises: %d (%s)", listRes.StatusCode, string(listRes.Body))
	}
	var exPage exercises.ExercisePage
	listRes.DecodeJSON(t, &exPage)
	var backSquat *exercises.ExerciseView
	for i := range exPage.Items {
		if exPage.Items[i].Name == "Back Squat" {
			backSquat = &exPage.Items[i]
			break
		}
	}
	if backSquat == nil || backSquat.ImageURL == "" || backSquat.ImageAuthor == "" || backSquat.ImageLicense == "" {
		t.Fatalf("expected Back Squat with image and credits, got %+v", backSquat)
	}

	// Coach creates a custom exercise.
	createExRes := api.DoAs(coach, http.MethodPost, "/v1/exercises", map[string]any{
		"name":         "Tempo Safety Bar Squat",
		"muscle_group": "quads",
		"equipment":    "barbell",
		"description":  "3-second eccentric tempo squat.",
	})
	if createExRes.StatusCode != http.StatusCreated {
		t.Fatalf("create custom exercise: %d (%s)", createExRes.StatusCode, string(createExRes.Body))
	}
	var customEx exercises.ExerciseView
	createExRes.DecodeJSON(t, &customEx)

	// Upload a 1200x900 PNG as purpose=exercise_image -> resized to 800x600 JPEG (R-IM2).
	imgID, _, w, h := uploadImageViaAPI(t, api, coach, "exercise_image", "image/png", makePNG(t, 1200, 900))
	if w != 800 || h != 600 {
		t.Fatalf("expected 800x600 resized exercise_image, got %dx%d", w, h)
	}

	// R-EX2: Coach cannot patch a shared exercise (403).
	forbidShared := api.DoAs(coach, http.MethodPatch, "/v1/exercises/"+backSquat.ID, map[string]any{
		"image_id": imgID,
	})
	if forbidShared.StatusCode != http.StatusForbidden {
		t.Fatalf("R-EX2: expected 403 for coach patching shared exercise, got %d (%s)", forbidShared.StatusCode, string(forbidShared.Body))
	}

	// R-EX2: Other coach cannot patch coach's custom exercise (403).
	forbidOther := api.DoAs(otherCoach, http.MethodPatch, "/v1/exercises/"+customEx.ID, map[string]any{
		"image_id": imgID,
	})
	if forbidOther.StatusCode != http.StatusForbidden {
		t.Fatalf("R-EX2: expected 403 for other coach patching custom exercise, got %d (%s)", forbidOther.StatusCode, string(forbidOther.Body))
	}

	// R-EX2: Owning coach patches custom exercise -> 200 with signed image_url.
	patchOwn := api.DoAs(coach, http.MethodPatch, "/v1/exercises/"+customEx.ID, map[string]any{
		"image_id": imgID,
	})
	if patchOwn.StatusCode != http.StatusOK {
		t.Fatalf("R-EX2: expected 200 for owning coach patching custom exercise, got %d (%s)", patchOwn.StatusCode, string(patchOwn.Body))
	}
	var patchedOwn exercises.ExerciseView
	patchOwn.DecodeJSON(t, &patchedOwn)
	if !strings.Contains(patchedOwn.ImageURL, "/dev-storage/images/"+imgID+".jpg") {
		t.Fatalf("expected signed custom exercise image URL, got %q", patchedOwn.ImageURL)
	}

	// R-EX3: Session exercises carry both shared image+credits and custom signed image_url.
	sessRes := api.DoAs(coach, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
		"title": "Lower Strength",
		"exercises": []map[string]any{
			{"exercise_id": backSquat.ID, "target_sets": 3, "target_reps": "5"},
			{"exercise_id": customEx.ID, "target_sets": 3, "target_reps": "8"},
		},
	})
	if sessRes.StatusCode != http.StatusCreated {
		t.Fatalf("create session: %d (%s)", sessRes.StatusCode, string(sessRes.Body))
	}
	var sess plans.SessionView
	sessRes.DecodeJSON(t, &sess)
	if len(sess.Exercises) != 2 {
		t.Fatalf("expected 2 session exercises, got %d", len(sess.Exercises))
	}
	if sess.Exercises[0].Exercise.ImageURL != "/exercise-images/back-squat.jpg" ||
		sess.Exercises[0].Exercise.ImageAuthor == "" ||
		sess.Exercises[0].Exercise.ImageLicense == "" ||
		sess.Exercises[0].Exercise.ImageSourceURL == "" {
		raw, _ := json.Marshal(sess.Exercises[0].Exercise)
		t.Fatalf("shared PlanExercise missing image/credits: %s", raw)
	}
	if !strings.Contains(sess.Exercises[1].Exercise.ImageURL, "/dev-storage/images/"+imgID+".jpg") {
		t.Fatalf("custom PlanExercise missing signed image_url: %+v", sess.Exercises[1].Exercise)
	}

	// R-EX2: Admin CAN patch a shared exercise (200).
	adminPatch := api.DoAs(admin, http.MethodPatch, "/v1/exercises/"+backSquat.ID, map[string]any{
		"image_id": imgID,
	})
	if adminPatch.StatusCode != http.StatusOK {
		t.Fatalf("R-EX2: expected 200 for admin patching shared exercise, got %d (%s)", adminPatch.StatusCode, string(adminPatch.Body))
	}
}
