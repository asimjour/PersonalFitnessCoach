package logging

import (
	"math"
	"sort"
	"time"
)

// AllowedPainAreas is the fixed allowlist from docs/spec/04-domain-rules.md §4.7 (R-L4).
var AllowedPainAreas = map[string]struct{}{
	"neck":           {},
	"shoulder_left":  {},
	"shoulder_right": {},
	"upper_back":     {},
	"lower_back":     {},
	"chest":          {},
	"elbow_left":     {},
	"elbow_right":    {},
	"wrist_left":     {},
	"wrist_right":    {},
	"hip_left":       {},
	"hip_right":      {},
	"knee_left":      {},
	"knee_right":     {},
	"ankle_left":     {},
	"ankle_right":    {},
	"other":          {},
}

// ProgressSet is a minimal input row for computing exercise progress (R-PR1).
type ProgressSet struct {
	CompletedAt time.Time
	Reps        *int32
	WeightKg    *float64
}

// DailyProgress summarizes one UTC day's performance for an exercise (R-PR1).
type DailyProgress struct {
	Date               string   `json:"date"`
	BestWeightKg       *float64 `json:"best_weight_kg"`
	BestEstimated1RMKg *float64 `json:"best_estimated_1rm_kg"`
	TotalVolumeKg      float64  `json:"total_volume_kg"`
}

// WeightRecord holds the all-time heaviest set weight.
type WeightRecord struct {
	WeightKg float64 `json:"weight_kg"`
	Reps     int32   `json:"reps"`
	Date     string  `json:"date"`
}

// Estimated1RMRecord holds the all-time best Epley estimated 1RM (reps <= 12).
type Estimated1RMRecord struct {
	Estimated1RMKg float64 `json:"estimated_1rm_kg"`
	WeightKg       float64 `json:"weight_kg"`
	Reps           int32   `json:"reps"`
	Date           string  `json:"date"`
}

// RepsAtWeightRecord holds the most reps performed at a given weight.
type RepsAtWeightRecord struct {
	WeightKg float64 `json:"weight_kg"`
	MaxReps  int32   `json:"max_reps"`
	Date     string  `json:"date"`
}

// PersonalRecords holds all-time personal records for an exercise (R-PR1).
type PersonalRecords struct {
	HeaviestWeight   *WeightRecord        `json:"heaviest_weight"`
	BestEstimated1RM *Estimated1RMRecord  `json:"best_estimated_1rm"`
	MostRepsByWeight []RepsAtWeightRecord `json:"most_reps_by_weight"`
}

// ProgressReport is the response shape for GET /v1/links/{link_id}/progress?exercise_id= (R-PR1).
type ProgressReport struct {
	ExerciseID string          `json:"exercise_id"`
	Days       []DailyProgress `json:"days"`
	Records    PersonalRecords `json:"records"`
}

// Epley1RM calculates the Epley estimated 1RM for reps in [1, 12] and weight > 0 (R-PR1).
func Epley1RM(weightKg float64, reps int32) (float64, bool) {
	if weightKg <= 0 || reps < 1 || reps > 12 {
		return 0, false
	}
	if reps == 1 {
		return round2(weightKg), true
	}
	return round2(weightKg * (1.0 + float64(reps)/30.0)), true
}

// ComputeProgress aggregates daily progress and all-time PRs for one exercise (R-PR1).
func ComputeProgress(exerciseID string, sets []ProgressSet) ProgressReport {
	byDay := make(map[string]*DailyProgress)
	mostReps := make(map[float64]RepsAtWeightRecord)

	var heaviest *WeightRecord
	var best1RM *Estimated1RMRecord

	for _, s := range sets {
		day := s.CompletedAt.UTC().Format("2006-01-02")
		dp, ok := byDay[day]
		if !ok {
			dp = &DailyProgress{Date: day}
			byDay[day] = dp
		}

		if s.WeightKg == nil {
			continue
		}
		w := round2(*s.WeightKg)
		reps := int32(0)
		if s.Reps != nil {
			reps = *s.Reps
		}

		if dp.BestWeightKg == nil || w > *dp.BestWeightKg {
			v := w
			dp.BestWeightKg = &v
		}

		if reps > 0 && w > 0 {
			dp.TotalVolumeKg = round2(dp.TotalVolumeKg + float64(reps)*w)
		}

		if est, ok := Epley1RM(w, reps); ok {
			if dp.BestEstimated1RMKg == nil || est > *dp.BestEstimated1RMKg {
				v := est
				dp.BestEstimated1RMKg = &v
			}
			if best1RM == nil || est > best1RM.Estimated1RMKg {
				best1RM = &Estimated1RMRecord{
					Estimated1RMKg: est,
					WeightKg:       w,
					Reps:           reps,
					Date:           day,
				}
			}
		}

		if w > 0 && reps > 0 {
			if heaviest == nil || w > heaviest.WeightKg || (w == heaviest.WeightKg && reps > heaviest.Reps) {
				heaviest = &WeightRecord{
					WeightKg: w,
					Reps:     reps,
					Date:     day,
				}
			}
			if prev, exists := mostReps[w]; !exists || reps > prev.MaxReps {
				mostReps[w] = RepsAtWeightRecord{
					WeightKg: w,
					MaxReps:  reps,
					Date:     day,
				}
			}
		}
	}

	dayKeys := make([]string, 0, len(byDay))
	for k := range byDay {
		dayKeys = append(dayKeys, k)
	}
	sort.Strings(dayKeys)

	days := make([]DailyProgress, 0, len(dayKeys))
	for _, k := range dayKeys {
		days = append(days, *byDay[k])
	}

	weightKeys := make([]float64, 0, len(mostReps))
	for w := range mostReps {
		weightKeys = append(weightKeys, w)
	}
	sort.Float64s(weightKeys)

	repsByWeight := make([]RepsAtWeightRecord, 0, len(weightKeys))
	for _, w := range weightKeys {
		repsByWeight = append(repsByWeight, mostReps[w])
	}

	return ProgressReport{
		ExerciseID: exerciseID,
		Days:       days,
		Records: PersonalRecords{
			HeaviestWeight:   heaviest,
			BestEstimated1RM: best1RM,
			MostRepsByWeight: repsByWeight,
		},
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
