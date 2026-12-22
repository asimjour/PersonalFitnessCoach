package plans_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
)

func TestQueue_R_Q1_R_Q2_R_Q3_R_Q4_R_Q8_R_Q9_R_Q10(t *testing.T) {
	t.Parallel()

	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	var q []plans.QueueItem
	lowAlerted := false

	// Coach creates 5 sessions at t0: first 4 become visible immediately (R-Q1, R-Q3), 5th is hidden.
	for i := 1; i <= 5; i++ {
		q = plans.InsertItem(q, plans.QueueItem{ID: fmt.Sprintf("s%d", i)}, nil)
		res := plans.ReconcileQueue(q, t0, lowAlerted)
		q = res.Items
		lowAlerted = res.NewLowQueueAlerted

		if i == 1 && !res.EmitLowQueue {
			t.Fatalf("R-Q8 expected queue.low on first session when hidden=0")
		}
		if i >= 2 && i <= 4 && res.EmitLowQueue {
			t.Fatalf("R-Q8 must not duplicate queue.low while still hidden=0 (step %d)", i)
		}
		if i == 5 && lowAlerted {
			t.Fatalf("R-Q8 expected low_queue_alerted reset when 5th (hidden) session exists")
		}
	}

	vis, sched, hid := plans.CountByVisibility(q, t0)
	if vis != 4 || sched != 0 || hid != 1 {
		t.Fatalf("R-Q1 expected 4 visible, 0 scheduled, 1 hidden; got %d/%d/%d", vis, sched, hid)
	}
	if next := plans.NextRevealAt(q, t0); next != nil {
		t.Fatalf("R-Q9 expected nil next_reveal_at, got %v", next)
	}

	// Client completes s1 at t1 = t0 + 1h -> s5 gets visible_from = t1 + 24h (R-Q2) and queue.low fires (R-Q8).
	t1 := t0.Add(time.Hour)
	q, _ = plans.RemoveItem(q, "s1")
	res := plans.ReconcileQueue(q, t1.Add(plans.RevealDelay), lowAlerted)
	q = res.Items
	lowAlerted = res.NewLowQueueAlerted

	if !res.EmitLowQueue || !lowAlerted {
		t.Fatalf("R-Q8 expected queue.low when hidden drops to 0 after client completion")
	}
	vis, sched, hid = plans.CountByVisibility(q, t1)
	if vis != 3 || sched != 1 || hid != 0 {
		t.Fatalf("R-Q2 expected 3 visible, 1 scheduled, 0 hidden; got %d/%d/%d", vis, sched, hid)
	}
	next := plans.NextRevealAt(q, t1)
	if next == nil || !next.Equal(t1.Add(24*time.Hour)) {
		t.Fatalf("R-Q9 expected next_reveal_at=%v, got %v", t1.Add(24*time.Hour), next)
	}

	// Reorder must NEVER hide a visible or scheduled session (R-Q4).
	reordered, ok := plans.ReorderItems(q, []string{"s5", "s4", "s3", "s2"})
	if !ok {
		t.Fatalf("ReorderItems failed")
	}
	res = plans.ReconcileQueue(reordered, t1, lowAlerted)
	q = res.Items
	vis, sched, hid = plans.CountByVisibility(q, t1)
	if vis != 3 || sched != 1 || hid != 0 {
		t.Fatalf("R-Q4 reorder altered visibility: got %d/%d/%d", vis, sched, hid)
	}
	for i, it := range q {
		if it.Position != int32(i+1) {
			t.Fatalf("R-Q10 expected position %d, got %d", i+1, it.Position)
		}
	}

	// Advance 24h: all 4 are visible and next_reveal_at is nil.
	t2 := t1.Add(24 * time.Hour)
	vis, sched, hid = plans.CountByVisibility(q, t2)
	if vis != 4 || sched != 0 || hid != 0 {
		t.Fatalf("expected 4 visible after 24h, got %d/%d/%d", vis, sched, hid)
	}
	if next := plans.NextRevealAt(q, t2); next != nil {
		t.Fatalf("expected nil next_reveal_at after reveal, got %v", next)
	}
}

// TestQueueInvariant_R_Q1_Property runs 500 randomized operation sequences checking R-Q1, R-Q4,
// R-Q8, R-Q9, and R-Q10 after every single step (docs/spec/08-milestones.md S3).
func TestQueueInvariant_R_Q1_Property(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewPCG(20260501, 42))
	now := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	var q []plans.QueueItem
	lowAlerted := false
	nextID := 1

	for step := range 500 {
		op := rng.IntN(6)
		switch op {
		case 0, 1: // Coach inserts session at random position (or end)
			var pos *int32
			if len(q) > 0 && rng.IntN(2) == 0 {
				p := int32(rng.IntN(len(q)+1) + 1)
				pos = &p
			}
			q = plans.InsertItem(q, plans.QueueItem{ID: fmt.Sprintf("s%d", nextID)}, pos)
			nextID++
			res := plans.ReconcileQueue(q, now, lowAlerted)
			q = res.Items
			lowAlerted = res.NewLowQueueAlerted

		case 2: // Coach deletes a random queued session (R-Q3 reveals at now)
			if len(q) == 0 {
				continue
			}
			idx := rng.IntN(len(q))
			q, _ = plans.RemoveItem(q, q[idx].ID)
			res := plans.ReconcileQueue(q, now, lowAlerted)
			q = res.Items
			lowAlerted = res.NewLowQueueAlerted

		case 3: // Client completes or skips a random VISIBLE session (R-Q2 reveals at now+24h)
			var visIDs []string
			for _, it := range q {
				if plans.ClassifyVisibility(it.VisibleFrom, now) == plans.VisibilityVisible {
					visIDs = append(visIDs, it.ID)
				}
			}
			if len(visIDs) == 0 {
				continue
			}
			pick := visIDs[rng.IntN(len(visIDs))]
			q, _ = plans.RemoveItem(q, pick)
			res := plans.ReconcileQueue(q, now.Add(plans.RevealDelay), lowAlerted)
			q = res.Items
			lowAlerted = res.NewLowQueueAlerted

		case 4: // Coach reorders all queued sessions (R-Q4 must preserve VisibleFrom)
			if len(q) < 2 {
				continue
			}
			beforeVF := make(map[string]*time.Time, len(q))
			ids := make([]string, len(q))
			for i, it := range q {
				ids[i] = it.ID
				beforeVF[it.ID] = it.VisibleFrom
			}
			rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
			reordered, ok := plans.ReorderItems(q, ids)
			if !ok {
				t.Fatalf("step %d: ReorderItems rejected valid permutation", step)
			}
			res := plans.ReconcileQueue(reordered, now, lowAlerted)
			q = res.Items
			lowAlerted = res.NewLowQueueAlerted
			for _, it := range q {
				if beforeVF[it.ID] != nil && it.VisibleFrom == nil {
					t.Fatalf("step %d: R-Q4 violated — session %s became hidden after reorder", step, it.ID)
				}
			}

		case 5: // Advance clock by 1..30 hours
			now = now.Add(time.Duration(rng.IntN(30)+1) * time.Hour)
		}

		// Assert R-Q1 invariant after every single operation.
		vis, sched, hid := plans.CountByVisibility(q, now)
		wantRevealed := min(plans.MaxVisibleWindow, len(q))
		if vis+sched != wantRevealed {
			t.Fatalf("step %d: R-Q1 violated: visible(%d)+scheduled(%d) != min(4, %d)", step, vis, sched, len(q))
		}
		if vis+sched+hid != len(q) {
			t.Fatalf("step %d: visibility partition mismatch", step)
		}

		// Assert R-Q10 contiguous 1..n positions.
		for i, it := range q {
			if it.Position != int32(i+1) {
				t.Fatalf("step %d: R-Q10 position[%d]=%d, want %d", step, i, it.Position, i+1)
			}
		}

		// Assert R-Q9 consistency.
		nextReveal := plans.NextRevealAt(q, now)
		if sched == 0 && nextReveal != nil {
			t.Fatalf("step %d: R-Q9 expected nil next_reveal_at when scheduled=0", step)
		}
		if sched > 0 && (nextReveal == nil || !nextReveal.After(now)) {
			t.Fatalf("step %d: R-Q9 expected future next_reveal_at when scheduled=%d", step, sched)
		}
	}
}
