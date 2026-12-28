package ai

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// FakeProposer is a deterministic, zero-network Proposer used in tests, CI, and local development (GEMINI_ENABLED=0).
type FakeProposer struct {
	Model string
}

// NewFakeProposer constructs the default deterministic fake proposer.
func NewFakeProposer() *FakeProposer {
	return &FakeProposer{Model: "fake-gemini-2.5-flash"}
}

// ModelName returns the fake model identifier.
func (f *FakeProposer) ModelName() string {
	if f.Model != "" {
		return f.Model
	}
	return "fake-gemini-2.5-flash"
}

// Propose deterministically picks 5 valid exercises from input.ExerciseLibrary while avoiding
// listed injury areas and recently queued exercise names.
func (f *FakeProposer) Propose(_ context.Context, input Context, _ []string) (RawResult, error) {
	if len(input.ExerciseLibrary) < 5 {
		return RawResult{Model: f.ModelName()}, fmt.Errorf("exercise library has fewer than 5 exercises")
	}

	injuredGroups := injuredMuscleGroups(input.Profile.InjuryAreas)
	for _, h := range input.RecentHistory {
		if h.CheckIn != nil && h.CheckIn.Pain {
			for k := range injuredMuscleGroups(h.CheckIn.PainAreas) {
				injuredGroups[k] = true
			}
		}
	}

	queuedNames := make(map[string]bool)
	for _, q := range input.QueuedSessions {
		for _, n := range q.Exercises {
			queuedNames[strings.ToLower(n)] = true
		}
	}

	noteLower := strings.ToLower(strings.TrimSpace(input.Note))
	preferUpper := strings.Contains(noteLower, "upper")
	preferLower := strings.Contains(noteLower, "lower")

	type scored struct {
		ex    LibraryExerciseContext
		score int
	}
	candidates := make([]scored, 0, len(input.ExerciseLibrary))
	for _, ex := range input.ExerciseLibrary {
		sc := 100
		mg := strings.ToLower(ex.MuscleGroup)
		if injuredGroups[mg] {
			sc -= 80
		}
		if queuedNames[strings.ToLower(ex.Name)] {
			sc -= 20
		}
		isUpper := mg == "chest" || mg == "back" || mg == "shoulders" || mg == "biceps" || mg == "triceps" || mg == "rear_delts"
		isLower := mg == "quads" || mg == "glutes" || mg == "hamstrings" || mg == "posterior_chain" || mg == "calves"
		if preferUpper && isUpper {
			sc += 30
		}
		if preferLower && isLower {
			sc += 30
		}
		candidates = append(candidates, scored{ex: ex, score: sc})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].ex.Name < candidates[j].ex.Name
	})

	picked := make([]ProposedExercise, 0, 5)
	for i := 0; i < 5; i++ {
		ex := candidates[i].ex
		var weight *float64
		if strings.ToLower(ex.Equipment) != "bodyweight" && ex.Equipment != "" {
			w := 40.0
			if i == 0 {
				w = 60.0
			}
			weight = &w
		}
		picked = append(picked, ProposedExercise{
			ExerciseID:     ex.ID,
			TargetSets:     3,
			TargetReps:     8,
			TargetWeightKg: weight,
			RestSeconds:    90,
			Notes:          "Controlled tempo with clean technique.",
		})
	}

	title := "AI Proposed Full-Body Strength"
	if preferUpper {
		title = "AI Proposed Upper-Body Strength"
	} else if preferLower {
		title = "AI Proposed Lower-Body Strength"
	}
	if note := strings.TrimSpace(input.Note); note != "" {
		suffix := note
		if len(suffix) > 60 {
			suffix = suffix[:60]
		}
		title = fmt.Sprintf("%s (%s)", title, suffix)
	}

	rationaleParts := []string{
		"Selected 5 balanced exercises from the coach's exercise library",
	}
	if len(input.Profile.InjuryAreas) > 0 {
		rationaleParts = append(rationaleParts, fmt.Sprintf("avoiding direct loading of reported injury areas (%s)", strings.Join(input.Profile.InjuryAreas, ", ")))
	}
	if len(input.QueuedSessions) > 0 {
		rationaleParts = append(rationaleParts, fmt.Sprintf("and rotating away from %d already-queued session(s)", len(input.QueuedSessions)))
	}
	if note := strings.TrimSpace(input.Note); note != "" {
		rationaleParts = append(rationaleParts, fmt.Sprintf("while incorporating the coach note: %q", note))
	}

	return RawResult{
		Output: ProposalOutput{
			Title:     title,
			Notes:     "Warm up for 5-8 minutes before starting. Keep 1-2 reps in reserve on working sets.",
			Rationale: strings.Join(rationaleParts, ", ") + ".",
			Exercises: picked,
		},
		Model: f.ModelName(),
		Usage: Usage{
			PromptTokens:     420,
			CandidatesTokens: 210,
			TotalTokens:      630,
		},
	}, nil
}

func injuredMuscleGroups(areas []string) map[string]bool {
	m := make(map[string]bool)
	for _, a := range areas {
		switch strings.ToLower(strings.TrimSpace(a)) {
		case "knee_left", "knee_right", "ankle_left", "ankle_right":
			m["quads"] = true
			m["calves"] = true
		case "lower_back":
			m["posterior_chain"] = true
			m["hamstrings"] = true
		case "shoulder_left", "shoulder_right":
			m["shoulders"] = true
			m["chest"] = true
		case "elbow_left", "elbow_right", "wrist_left", "wrist_right":
			m["biceps"] = true
			m["triceps"] = true
		case "hip_left", "hip_right":
			m["glutes"] = true
			m["quads"] = true
		case "upper_back", "neck":
			m["back"] = true
			m["rear_delts"] = true
		}
	}
	return m
}
