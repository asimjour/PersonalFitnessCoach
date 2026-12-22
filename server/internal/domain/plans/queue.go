package plans

import (
	"time"
)

// MaxVisibleWindow is the invariant window size (visible + scheduled = min(4, queued)) in R-Q1.
const MaxVisibleWindow = 4

// RevealDelay is the 24-hour unlock delay when a client completes or skips a session (R-Q2).
const RevealDelay = 24 * time.Hour

// Visibility classifies a queued session at a given point in time (docs/spec/04-domain-rules.md §4.6).
type Visibility string

const (
	VisibilityVisible   Visibility = "visible"
	VisibilityScheduled Visibility = "scheduled"
	VisibilityHidden    Visibility = "hidden"
)

// QueueItem is the minimal pure representation of a queued session for queue reconciliation.
type QueueItem struct {
	ID          string
	Position    int32
	VisibleFrom *time.Time
}

// ReconcileResult describes the post-reconciliation queue state and side effects.
type ReconcileResult struct {
	Items              []QueueItem
	RevealedIDs        []string
	HiddenCount        int
	EmitLowQueue       bool
	NewLowQueueAlerted bool
}

// ClassifyVisibility returns visible, scheduled, or hidden for a queued session at time now.
func ClassifyVisibility(visibleFrom *time.Time, now time.Time) Visibility {
	if visibleFrom == nil {
		return VisibilityHidden
	}
	if !visibleFrom.UTC().After(now.UTC()) {
		return VisibilityVisible
	}
	return VisibilityScheduled
}

// ReconcileQueue enforces R-Q1, R-Q2/R-Q3, R-Q4, R-Q8, and R-Q10 as a pure function:
//   - Renumbers positions 1..len(items) in slice order (R-Q10).
//   - Preserves existing visible_from timestamps (R-Q4: never hides a visible/scheduled session).
//   - Restores count(visible)+count(scheduled) = min(4, len(items)) by assigning revealAt
//     to the lowest-position hidden sessions (R-Q1, R-Q2, R-Q3).
//   - Evaluates the low-queue alert edge trigger and reset flag (R-Q8).
func ReconcileQueue(items []QueueItem, revealAt time.Time, prevLowQueueAlerted bool) ReconcileResult {
	revealUTC := revealAt.UTC()
	out := make([]QueueItem, len(items))
	revealedCount := 0
	for i, it := range items {
		var vf *time.Time
		if it.VisibleFrom != nil {
			t := it.VisibleFrom.UTC()
			vf = &t
			revealedCount++
		}
		out[i] = QueueItem{
			ID:          it.ID,
			Position:    int32(i + 1),
			VisibleFrom: vf,
		}
	}

	target := min(MaxVisibleWindow, len(out))
	var revealedIDs []string
	for i := range out {
		if revealedCount >= target {
			break
		}
		if out[i].VisibleFrom == nil {
			t := revealUTC
			out[i].VisibleFrom = &t
			revealedIDs = append(revealedIDs, out[i].ID)
			revealedCount++
		}
	}

	hiddenCount := 0
	for _, it := range out {
		if it.VisibleFrom == nil {
			hiddenCount++
		}
	}

	// Rule R-Q8: emit queue.low once when count(hidden) = 0; reset when a hidden session exists again.
	newAlerted := prevLowQueueAlerted
	emitLowQueue := false
	if hiddenCount == 0 {
		if !prevLowQueueAlerted {
			emitLowQueue = true
			newAlerted = true
		}
	} else {
		newAlerted = false
	}

	return ReconcileResult{
		Items:              out,
		RevealedIDs:        revealedIDs,
		HiddenCount:        hiddenCount,
		EmitLowQueue:       emitLowQueue,
		NewLowQueueAlerted: newAlerted,
	}
}

// InsertItem inserts item into items at 1-based position pos (nil or > len+1 appends to end per R-Q10).
func InsertItem(items []QueueItem, item QueueItem, pos *int32) []QueueItem {
	idx := len(items)
	if pos != nil {
		p := int(*pos) - 1
		if p < 0 {
			p = 0
		}
		if p < len(items) {
			idx = p
		}
	}
	out := make([]QueueItem, 0, len(items)+1)
	out = append(out, items[:idx]...)
	out = append(out, item)
	out = append(out, items[idx:]...)
	return out
}

// RemoveItem removes the item with id from items, preserving relative order.
func RemoveItem(items []QueueItem, id string) ([]QueueItem, bool) {
	out := make([]QueueItem, 0, len(items))
	removed := false
	for _, it := range items {
		if it.ID == id {
			removed = true
			continue
		}
		out = append(out, it)
	}
	return out, removed
}

// ReorderItems reorders items to match orderedIDs without altering VisibleFrom (R-Q4).
func ReorderItems(items []QueueItem, orderedIDs []string) ([]QueueItem, bool) {
	if len(items) != len(orderedIDs) {
		return nil, false
	}
	byID := make(map[string]QueueItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	seen := make(map[string]struct{}, len(orderedIDs))
	out := make([]QueueItem, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		if _, dup := seen[id]; dup {
			return nil, false
		}
		it, ok := byID[id]
		if !ok {
			return nil, false
		}
		seen[id] = struct{}{}
		out = append(out, it)
	}
	return out, true
}

// NextRevealAt returns the earliest scheduled visible_from (> now), or nil (R-Q9).
func NextRevealAt(items []QueueItem, now time.Time) *time.Time {
	nowUTC := now.UTC()
	var earliest *time.Time
	for _, it := range items {
		if it.VisibleFrom == nil {
			continue
		}
		vf := it.VisibleFrom.UTC()
		if vf.After(nowUTC) {
			if earliest == nil || vf.Before(*earliest) {
				t := vf
				earliest = &t
			}
		}
	}
	return earliest
}

// CountByVisibility counts visible, scheduled, and hidden items at time now.
func CountByVisibility(items []QueueItem, now time.Time) (visible, scheduled, hidden int) {
	for _, it := range items {
		switch ClassifyVisibility(it.VisibleFrom, now) {
		case VisibilityVisible:
			visible++
		case VisibilityScheduled:
			scheduled++
		case VisibilityHidden:
			hidden++
		}
	}
	return visible, scheduled, hidden
}
