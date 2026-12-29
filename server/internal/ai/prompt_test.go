package ai_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

var updateGolden = flag.Bool("update", false, "update golden files")

func sampleContext() ai.Context {
	days := int32(4)
	mins := int32(45)
	reps := int32(8)
	weight := 70.0
	rpe := 7.5
	return ai.Context{
		Profile: ai.ProfileContext{
			About:           "Busy professional training before work.",
			ExperienceLevel: "intermediate",
			TrainingFocus:   []string{"strength", "mobility"},
			Goals:           "Build upper-body strength and maintain mobility.",
			Injuries:        "Mild left knee soreness on deep knee flexion.",
			InjuryAreas:     []string{"knee_left"},
			CurrentRoutine:  "Upper/lower split",
			DaysPerWeek:     &days,
			SessionMinutes:  &mins,
			Equipment:       "Barbell, dumbbells, cables",
			Schedule:        "Mon/Tue/Thu/Fri",
			Preferences:     "Prefers supersets for accessories.",
			Summary:         "Consistent lifter; monitor knee load.",
		},
		CoachInstructions:  "",
		ClientInstructions: "Keep sessions to 45 minutes max.",
		RecentHistory: []ai.HistorySessionContext{
			{
				Status:  "completed",
				Title:   "Upper A",
				DaysAgo: 2,
				Exercises: []ai.HistoryExerciseContext{
					{
						Name: "Barbell Bench Press",
						Sets: []ai.HistorySetContext{{SetNumber: 1, Reps: &reps, WeightKg: &weight, RPE: &rpe}},
					},
				},
				CheckIn: &ai.HistoryCheckInContext{
					Effort:    7,
					Feeling:   4,
					Pain:      false,
					PainAreas: []string{},
					Note:      "Felt crisp",
				},
			},
		},
		QueuedSessions: []ai.QueuedSessionContext{
			{Title: "Lower Hinge", Exercises: []string{"Romanian Deadlift", "Barbell Hip Thrust"}},
		},
		ExerciseLibrary: []ai.LibraryExerciseContext{
			{ID: "00000000-0000-4000-8000-000000000001", Name: "Barbell Bench Press", MuscleGroup: "chest", Equipment: "barbell"},
			{ID: "00000000-0000-4000-8000-000000000002", Name: "Seated Cable Row", MuscleGroup: "back", Equipment: "cable"},
			{ID: "00000000-0000-4000-8000-000000000003", Name: "Overhead Press", MuscleGroup: "shoulders", Equipment: "barbell"},
			{ID: "00000000-0000-4000-8000-000000000004", Name: "Lat Pulldown", MuscleGroup: "back", Equipment: "cable"},
			{ID: "00000000-0000-4000-8000-000000000005", Name: "Face Pull", MuscleGroup: "rear_delts", Equipment: "cable"},
			{ID: "00000000-0000-4000-8000-000000000006", Name: "Back Squat", MuscleGroup: "quads", Equipment: "barbell"},
		},
		Note: "upper body today, 45 minutes",
	}
}

func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden %s: %v", path, err)
		}
		return
	}
	wantBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (run with -update to create)", path, err)
	}
	if got != string(wantBytes) {
		t.Fatalf("golden mismatch for %s:\n--- GOT ---\n%s\n--- WANT ---\n%s", name, got, string(wantBytes))
	}
}

func TestBuildUserPrompt_Golden(t *testing.T) {
	ctx := sampleContext()
	assertGolden(t, "prompt_basic.golden.txt", ai.BuildUserPrompt(ctx, nil))
	assertGolden(t, "prompt_with_errors.golden.txt", ai.BuildUserPrompt(ctx, []string{
		"exercises must contain between 5 and 8 items, got 3",
		`exercises[0].exercise_id "bad-id" is not in the given exercise library`,
	}))
}

type scriptedProposer struct {
	calls   int
	lastErr []string
	fn      func(call int, valErrs []string) (ai.RawResult, error)
}

func (s *scriptedProposer) ModelName() string { return "scripted-test-model" }
func (s *scriptedProposer) Propose(_ context.Context, _ ai.Context, valErrs []string) (ai.RawResult, error) {
	s.calls++
	s.lastErr = append([]string(nil), valErrs...)
	return s.fn(s.calls, valErrs)
}

func TestGenerateWithRetry_ValidationRetryFailureAndSafeLogging(t *testing.T) {
	input := sampleContext()
	fake := ai.NewFakeProposer()
	validRaw, err := fake.Propose(context.Background(), input, nil)
	if err != nil {
		t.Fatalf("fake propose: %v", err)
	}

	// 1. First attempt fails validation (too few exercises + invalid exercise_id); second attempt succeeds (R-AI6).
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	retryProposer := &scriptedProposer{
		fn: func(call int, _ []string) (ai.RawResult, error) {
			if call == 1 {
				return ai.RawResult{
					Model: "scripted-test-model",
					Usage: ai.Usage{PromptTokens: 100, CandidatesTokens: 50, TotalTokens: 150},
					Output: ai.ProposalOutput{
						Title:     "Bad Proposal",
						Rationale: "Too short",
						Exercises: []ai.ProposedExercise{
							{ExerciseID: "not-in-library", TargetSets: 20, TargetReps: 100, RestSeconds: 900},
						},
					},
				}, nil
			}
			return validRaw, nil
		},
	}

	res, err := ai.GenerateWithRetry(context.Background(), retryProposer, input, logger)
	if err != nil {
		t.Fatalf("expected retry success, got %v", err)
	}
	if retryProposer.calls != 2 || res.Attempts != 2 || len(retryProposer.lastErr) == 0 {
		t.Fatalf("expected 2 attempts with validation errors appended, calls=%d attempts=%d errs=%v", retryProposer.calls, res.Attempts, retryProposer.lastErr)
	}

	// R-AI12: Logs must contain model/tokens/outcome and NEVER profile text, coach instructions, notes, or rationale.
	logs := logBuf.String()
	for _, want := range []string{`"model"`, `"latency_ms"`, `"prompt_tokens"`, `"candidates_tokens"`, `"total_tokens"`, `"outcome":"ok"`} {
		if !strings.Contains(logs, want) {
			t.Errorf("expected log field %s in %s", want, logs)
		}
	}
	for _, secret := range []string{"Busy professional", "Consistent lifter", "Keep sessions to 45", "upper body today", res.Output.Rationale, res.Output.Title} {
		if strings.Contains(logs, secret) {
			t.Errorf("R-AI12 violation: sensitive text %q leaked into logs: %s", secret, logs)
		}
	}

	// 2. Both attempts fail validation -> ErrAIFailed (502 ai_failed).
	alwaysBad := &scriptedProposer{
		fn: func(_ int, _ []string) (ai.RawResult, error) {
			return ai.RawResult{
				Model:  "scripted-test-model",
				Output: ai.ProposalOutput{Title: "Still Bad", Rationale: "Bad", Exercises: []ai.ProposedExercise{}},
			}, nil
		},
	}
	if _, err := ai.GenerateWithRetry(context.Background(), alwaysBad, input, logger); !errors.Is(err, domain.ErrAIFailed) {
		t.Fatalf("expected domain.ErrAIFailed on double validation failure, got %v", err)
	}
	if alwaysBad.calls != 2 {
		t.Fatalf("expected exactly 2 attempts on double failure, got %d", alwaysBad.calls)
	}

	// 3. Schema & Gemini 3.8 Flash defaults sanity check (D-W11-3).
	if ai.DefaultModel != "gemini-3.8-flash" {
		t.Fatalf("expected DefaultModel gemini-3.8-flash, got %q", ai.DefaultModel)
	}
	if ai.DefaultLocation != "us" {
		t.Fatalf("expected DefaultLocation us, got %q", ai.DefaultLocation)
	}
	schema := ai.ResponseJSONSchema()
	if schema["type"] != "object" {
		t.Fatalf("unexpected root schema type: %v", schema["type"])
	}
	props := schema["properties"].(map[string]any)
	exSchema := props["exercises"].(map[string]any)
	if exSchema["minItems"] != 5 || exSchema["maxItems"] != 8 {
		t.Fatalf("expected exercises minItems=5 maxItems=8, got min=%v max=%v", exSchema["minItems"], exSchema["maxItems"])
	}
}
