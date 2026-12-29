// Command aismoke makes one real Vertex AI Gemini session-proposal call using
// Application Default Credentials (ADC) against a seeded client context, validates
// the structured JSON output, and prints the result. Run manually via `make ai-smoke`.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
)

func main() {
	project := os.Getenv("GEMINI_PROJECT")
	if project == "" {
		project = os.Getenv("GOOGLE_CLOUD_PROJECT")
	}
	if project == "" {
		project = os.Getenv("FIREBASE_PROJECT_ID")
	}
	if project == "" {
		fmt.Fprintln(os.Stderr, "ERROR: set GEMINI_PROJECT or GOOGLE_CLOUD_PROJECT (with ADC via gcloud auth application-default login)")
		os.Exit(1)
	}
	location := os.Getenv("GEMINI_LOCATION")
	if location == "" {
		location = ai.DefaultLocation
	}
	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		model = ai.DefaultModel
	}

	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()

	proposer, err := ai.NewVertexProposer(ctx, project, location, model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: init vertex proposer: %v\n", err)
		os.Exit(1)
	}

	days := int32(3)
	mins := int32(45)
	w80 := 80.0
	reps8 := int32(8)
	rpe75 := 7.5
	sampleCtx := ai.Context{
		Profile: ai.ProfileContext{
			About:           "Busy engineer getting back into barbell training after a year off.",
			ExperienceLevel: "intermediate",
			TrainingFocus:   []string{"strength", "general_health"},
			Goals:           "Build upper-body strength while keeping left knee comfortable.",
			Injuries:        "Mild left knee patellar tenderness on deep loaded squats.",
			InjuryAreas:     []string{"knee_left"},
			CurrentRoutine:  "3x/week full body",
			DaysPerWeek:     &days,
			SessionMinutes:  &mins,
			Equipment:       "Full gym: barbells, dumbbells, cables, pull-up bar",
			Schedule:        "Mon/Wed/Fri mornings",
			Preferences:     "Enjoys compound lifts, dislikes long cardio",
			Summary:         "Responds well to moderate RPE 7-8 progression.",
		},
		CoachInstructions:  ai.DefaultCoachInstructions,
		ClientInstructions: "Keep sessions to 45 minutes and protect the left knee.",
		RecentHistory: []ai.HistorySessionContext{
			{
				Status:  "completed",
				Title:   "Upper A",
				DaysAgo: 3,
				Exercises: []ai.HistoryExerciseContext{
					{
						Name: "Barbell Bench Press",
						Sets: []ai.HistorySetContext{{SetNumber: 1, Reps: &reps8, WeightKg: &w80, RPE: &rpe75}},
					},
				},
				CheckIn: &ai.HistoryCheckInContext{Effort: 7, Feeling: 4, Pain: false, PainAreas: []string{}, Note: "Felt strong"},
			},
		},
		QueuedSessions: []ai.QueuedSessionContext{
			{Title: "Lower Hinge Focus", Exercises: []string{"Romanian Deadlift", "Barbell Hip Thrust"}},
		},
		ExerciseLibrary: []ai.LibraryExerciseContext{
			{ID: "00000000-0000-4000-8000-000000000001", Name: "Barbell Bench Press", MuscleGroup: "chest", Equipment: "barbell"},
			{ID: "00000000-0000-4000-8000-000000000002", Name: "Incline Dumbbell Press", MuscleGroup: "chest", Equipment: "dumbbell"},
			{ID: "00000000-0000-4000-8000-000000000003", Name: "Seated Cable Row", MuscleGroup: "back", Equipment: "cable"},
			{ID: "00000000-0000-4000-8000-000000000004", Name: "Lat Pulldown", MuscleGroup: "back", Equipment: "cable"},
			{ID: "00000000-0000-4000-8000-000000000005", Name: "Face Pull", MuscleGroup: "rear_delts", Equipment: "cable"},
			{ID: "00000000-0000-4000-8000-000000000006", Name: "Overhead Press", MuscleGroup: "shoulders", Equipment: "barbell"},
			{ID: "00000000-0000-4000-8000-000000000007", Name: "Front Plank", MuscleGroup: "core", Equipment: "bodyweight"},
			{ID: "00000000-0000-4000-8000-000000000008", Name: "Back Squat", MuscleGroup: "quads", Equipment: "barbell"},
		},
		Note: "upper body today, 45 minutes",
	}

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	res, err := ai.GenerateWithRetry(ctx, proposer, sampleCtx, logger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: proposal failed: %v\n", err)
		os.Exit(1)
	}

	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(out))
}
