package logging_test

import (
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/logging"
)

func i32(v int32) *int32     { return &v }
func f64(v float64) *float64 { return &v }

func TestProgressMath_R_PR1(t *testing.T) {
	t.Parallel()

	d1 := time.Date(2026, 5, 1, 14, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 5, 5, 14, 0, 0, 0, time.UTC)

	report := logging.ComputeProgress("ex-squat", []logging.ProgressSet{
		{CompletedAt: d1, Reps: i32(5), WeightKg: f64(100)}, // vol 500, 1RM = 116.67
		{CompletedAt: d1, Reps: i32(15), WeightKg: f64(80)}, // vol 1200, reps > 12 -> no Epley 1RM
		{CompletedAt: d2, Reps: i32(8), WeightKg: f64(100)}, // vol 800, 1RM = 126.67, most reps at 100kg = 8
		{CompletedAt: d2, Reps: i32(1), WeightKg: f64(120)}, // vol 120, 1RM = 120, heaviest = 120
	})

	if len(report.Days) != 2 {
		t.Fatalf("expected 2 days, got %d", len(report.Days))
	}
	if report.Days[0].Date != "2026-05-01" || *report.Days[0].BestWeightKg != 100 || *report.Days[0].BestEstimated1RMKg != 116.67 || report.Days[0].TotalVolumeKg != 1700 {
		t.Fatalf("day 1 mismatch: %+v", report.Days[0])
	}
	if report.Days[1].Date != "2026-05-05" || *report.Days[1].BestWeightKg != 120 || *report.Days[1].BestEstimated1RMKg != 126.67 || report.Days[1].TotalVolumeKg != 920 {
		t.Fatalf("day 2 mismatch: %+v", report.Days[1])
	}
	if report.Records.HeaviestWeight == nil || report.Records.HeaviestWeight.WeightKg != 120 {
		t.Fatalf("heaviest mismatch: %+v", report.Records.HeaviestWeight)
	}
	if report.Records.BestEstimated1RM == nil || report.Records.BestEstimated1RM.Estimated1RMKg != 126.67 {
		t.Fatalf("best 1RM mismatch: %+v", report.Records.BestEstimated1RM)
	}
	if len(report.Records.MostRepsByWeight) != 3 {
		t.Fatalf("expected 3 weight PR rows, got %+v", report.Records.MostRepsByWeight)
	}
	// At 100kg, max reps must be 8 (from day 2).
	if report.Records.MostRepsByWeight[1].WeightKg != 100 || report.Records.MostRepsByWeight[1].MaxReps != 8 {
		t.Fatalf("most reps at 100kg mismatch: %+v", report.Records.MostRepsByWeight[1])
	}
}
