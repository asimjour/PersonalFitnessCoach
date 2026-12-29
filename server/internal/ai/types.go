package ai

import (
	"context"
	"time"
)

// Default settings verified against Vertex AI Gemini 3.8 Flash docs (docs/decisions/web-build-log.md D-W11-3).
// Legacy sampling parameters (temperature, top_p, top_k) are deprecated/ignored on Gemini 3.8 and omitted;
// gemini-3.8-flash is served on multi-region "us" (not "us-central1"), keeping ML processing in the US.
const (
	DefaultModel      = "gemini-3.8-flash"
	DefaultLocation   = "us"
	PerAttemptTimeout = 40 * time.Second
)

// SpotterAIActorID is the deterministic UUID of the platform "Spotter AI" agent actor seeded by migration 00014 (R-AI7).
const SpotterAIActorID = "00000000-0000-4000-8000-00000000a101"

// ProfileContext holds the latest client profile fields sent to the model (no PII: no names, emails, photos, or actor IDs).
type ProfileContext struct {
	About           string   `json:"about"`
	ExperienceLevel string   `json:"experience_level"`
	TrainingFocus   []string `json:"training_focus"`
	Goals           string   `json:"goals"`
	Injuries        string   `json:"injuries"`
	InjuryAreas     []string `json:"injury_areas"`
	CurrentRoutine  string   `json:"current_routine"`
	DaysPerWeek     *int32   `json:"days_per_week"`
	SessionMinutes  *int32   `json:"session_minutes"`
	Equipment       string   `json:"equipment"`
	Schedule        string   `json:"schedule"`
	Preferences     string   `json:"preferences"`
	Summary         string   `json:"summary"`
}

// HistorySetContext represents one logged set from recent history.
type HistorySetContext struct {
	SetNumber int32    `json:"set_number"`
	Reps      *int32   `json:"reps"`
	WeightKg  *float64 `json:"weight_kg"`
	RPE       *float64 `json:"rpe"`
}

// HistoryExerciseContext represents one exercise and its logged sets inside a past session.
type HistoryExerciseContext struct {
	Name string              `json:"name"`
	Sets []HistorySetContext `json:"sets"`
}

// HistoryCheckInContext represents a post-session check-in from recent history.
type HistoryCheckInContext struct {
	Effort    int32    `json:"effort"`
	Feeling   int32    `json:"feeling"`
	Pain      bool     `json:"pain"`
	PainAreas []string `json:"pain_areas"`
	Note      string   `json:"note"`
}

// HistorySessionContext represents one completed or skipped session from the past 90 days (newest first, up to 8).
type HistorySessionContext struct {
	Status    string                   `json:"status"`
	Title     string                   `json:"title"`
	DaysAgo   int                      `json:"days_ago"`
	Exercises []HistoryExerciseContext `json:"exercises"`
	CheckIn   *HistoryCheckInContext   `json:"check_in"`
}

// QueuedSessionContext summarizes an already-queued session so the proposal avoids repeating it.
type QueuedSessionContext struct {
	Title     string   `json:"title"`
	Exercises []string `json:"exercises"`
}

// LibraryExerciseContext represents one exercise the coach can prescribe (shared plus coach's own).
type LibraryExerciseContext struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	MuscleGroup string `json:"muscle_group"`
	Equipment   string `json:"equipment"`
}

// Context is the complete, PII-free model input stored in plan_sessions.ai_context (R-AI3).
type Context struct {
	Profile            ProfileContext           `json:"profile"`
	CoachInstructions  string                   `json:"coach_instructions"`
	ClientInstructions string                   `json:"client_instructions"`
	RecentHistory      []HistorySessionContext  `json:"recent_history"`
	QueuedSessions     []QueuedSessionContext   `json:"queued_sessions"`
	ExerciseLibrary    []LibraryExerciseContext `json:"exercise_library"`
	Note               string                   `json:"note"`
}

// ProposedExercise is one validated exercise returned by the model (R-AI6).
type ProposedExercise struct {
	ExerciseID     string   `json:"exercise_id"`
	TargetSets     int      `json:"target_sets"`
	TargetReps     int      `json:"target_reps"`
	TargetWeightKg *float64 `json:"target_weight_kg"`
	RestSeconds    int      `json:"rest_seconds"`
	Notes          string   `json:"notes"`
}

// ProposalOutput is the structured JSON object returned by the model (R-AI6).
type ProposalOutput struct {
	Title     string             `json:"title"`
	Notes     string             `json:"notes"`
	Rationale string             `json:"rationale"`
	Exercises []ProposedExercise `json:"exercises"`
}

// Usage captures token accounting for safe operational logging (R-AI12).
type Usage struct {
	PromptTokens     int32
	CandidatesTokens int32
	ThoughtsTokens   int32
	TotalTokens      int32
}

// RawResult is returned by a single Proposer.Propose call before post-validation.
type RawResult struct {
	Output ProposalOutput
	Model  string
	Usage  Usage
}

// Result is the validated outcome of GenerateWithRetry.
type Result struct {
	Output    ProposalOutput
	Model     string
	Usage     Usage
	LatencyMs int64
	Attempts  int
}

// Proposer generates one structured session proposal from a sanitized Context (R-AI2).
type Proposer interface {
	Propose(ctx context.Context, input Context, validationErrors []string) (RawResult, error)
	ModelName() string
}
