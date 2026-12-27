package profile

import (
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// LabeledOption represents one server-defined choice and its display label (R-CP7, W-1).
type LabeledOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// OptionsResponse is the payload returned by GET /v1/profile/options (R-CP7).
type OptionsResponse struct {
	ExperienceLevels []LabeledOption `json:"experience_levels"`
	TrainingFocuses  []LabeledOption `json:"training_focuses"`
	InjuryAreas      []LabeledOption `json:"injury_areas"`
}

var experienceLevelOptions = []LabeledOption{
	{Value: "beginner", Label: "Beginner"},
	{Value: "intermediate", Label: "Intermediate"},
	{Value: "advanced", Label: "Advanced"},
}

var trainingFocusOptions = []LabeledOption{
	{Value: "strength", Label: "Strength"},
	{Value: "muscle_gain", Label: "Muscle gain"},
	{Value: "fat_loss", Label: "Fat loss"},
	{Value: "endurance", Label: "Endurance"},
	{Value: "mobility", Label: "Mobility"},
	{Value: "sport_performance", Label: "Sport performance"},
	{Value: "general_health", Label: "General health"},
	{Value: "injury_recovery", Label: "Injury recovery"},
}

// R-L4 body-area list with human-readable labels.
var injuryAreaOptions = []LabeledOption{
	{Value: "neck", Label: "Neck"},
	{Value: "shoulder_left", Label: "Left shoulder"},
	{Value: "shoulder_right", Label: "Right shoulder"},
	{Value: "upper_back", Label: "Upper back"},
	{Value: "lower_back", Label: "Lower back"},
	{Value: "chest", Label: "Chest"},
	{Value: "elbow_left", Label: "Left elbow"},
	{Value: "elbow_right", Label: "Right elbow"},
	{Value: "wrist_left", Label: "Left wrist"},
	{Value: "wrist_right", Label: "Right wrist"},
	{Value: "hip_left", Label: "Left hip"},
	{Value: "hip_right", Label: "Right hip"},
	{Value: "knee_left", Label: "Left knee"},
	{Value: "knee_right", Label: "Right knee"},
	{Value: "ankle_left", Label: "Left ankle"},
	{Value: "ankle_right", Label: "Right ankle"},
	{Value: "other", Label: "Other"},
}

var validExperienceLevels = optionSet(experienceLevelOptions)
var validTrainingFocuses = optionSet(trainingFocusOptions)
var validInjuryAreas = optionSet(injuryAreaOptions)

func optionSet(opts []LabeledOption) map[string]struct{} {
	m := make(map[string]struct{}, len(opts))
	for _, o := range opts {
		m[o.Value] = struct{}{}
	}
	return m
}

// Options returns a fresh copy of all server-defined profile option lists (R-CP7).
func Options() OptionsResponse {
	exp := make([]LabeledOption, len(experienceLevelOptions))
	copy(exp, experienceLevelOptions)
	foc := make([]LabeledOption, len(trainingFocusOptions))
	copy(foc, trainingFocusOptions)
	inj := make([]LabeledOption, len(injuryAreaOptions))
	copy(inj, injuryAreaOptions)
	return OptionsResponse{
		ExperienceLevels: exp,
		TrainingFocuses:  foc,
		InjuryAreas:      inj,
	}
}

func validateExperienceLevel(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if _, ok := validExperienceLevels[v]; !ok {
		return "", domain.ValidationError("experience_level", "must be '', 'beginner', 'intermediate', or 'advanced'")
	}
	return v, nil
}

func validateOptionSlice(field string, values []string, allowed map[string]struct{}) ([]string, error) {
	if len(values) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if _, ok := allowed[v]; !ok {
			return nil, domain.ValidationErrorf(field, "invalid value %q", raw)
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out, nil
}

func validateDaysPerWeek(v *int32) (pgtype.Int4, error) {
	if v == nil {
		return pgtype.Int4{}, nil
	}
	if *v < 0 || *v > 7 {
		return pgtype.Int4{}, domain.ValidationError("days_per_week", "must be between 0 and 7")
	}
	return pgtype.Int4{Int32: *v, Valid: true}, nil
}

func validateSessionMinutes(v *int32) (pgtype.Int4, error) {
	if v == nil {
		return pgtype.Int4{}, nil
	}
	if *v < 10 || *v > 240 {
		return pgtype.Int4{}, domain.ValidationError("session_minutes", "must be between 10 and 240")
	}
	return pgtype.Int4{Int32: *v, Valid: true}, nil
}

// ComputeMissingFields returns the ordered list of intake step keys still empty (R-CP7).
// Order matches the 8 guided "About me" steps.
func ComputeMissingFields(r db.ClientProfileVersion) []string {
	missing := make([]string, 0, 8)
	if strings.TrimSpace(r.About) == "" {
		missing = append(missing, "about")
	}
	if strings.TrimSpace(r.ExperienceLevel) == "" {
		missing = append(missing, "experience_level")
	}
	if len(r.TrainingFocus) == 0 {
		missing = append(missing, "training_focus")
	}
	if strings.TrimSpace(r.Goals) == "" {
		missing = append(missing, "goals")
	}
	if len(r.InjuryAreas) == 0 && strings.TrimSpace(r.Injuries) == "" {
		missing = append(missing, "injuries")
	}
	if !r.DaysPerWeek.Valid && !r.SessionMinutes.Valid && strings.TrimSpace(r.CurrentRoutine) == "" {
		missing = append(missing, "current_routine")
	}
	if strings.TrimSpace(r.Equipment) == "" {
		missing = append(missing, "equipment")
	}
	if strings.TrimSpace(r.Schedule) == "" && strings.TrimSpace(r.Preferences) == "" {
		missing = append(missing, "schedule")
	}
	return missing
}

// AllIntakeFields returns all 8 missing fields for a client with no profile version yet.
func AllIntakeFields() []string {
	return ComputeMissingFields(db.ClientProfileVersion{})
}

// IsIncomplete reports whether a client's latest profile version still has missing intake fields (R-CP7).
func IsIncomplete(latest *db.ClientProfileVersion) bool {
	if latest == nil {
		return true
	}
	return len(ComputeMissingFields(*latest)) > 0
}
