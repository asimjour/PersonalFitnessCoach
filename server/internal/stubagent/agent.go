// Package stubagent implements the deterministic, rule-based test agent described in
// docs/spec/07-testing.md §7.2. It contains NO AI and calls NO model; it polls GET /v1/events
// with an agent API key and reacts with fixed rules to exercise AI coach and assistant plumbing.
package stubagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Config configures a stub agent client.
type Config struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// StepResult reports what one poll-and-react step processed.
type StepResult struct {
	EventsSeen   int
	ActionsTaken int
	NextCursor   string
}

// Agent polls GET /v1/events and applies fixed rules over the HTTP API.
type Agent struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client

	cursor    string
	actorID   string
	actorRole string // "coach" (AI coach) or "none" (assistant)
	ready     bool
}

// New constructs a scripted stub Agent.
func New(cfg Config) *Agent {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Agent{
		baseURL:    strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		apiKey:     strings.TrimSpace(cfg.APIKey),
		httpClient: hc,
	}
}

// Cursor returns the agent's current event-feed cursor.
func (a *Agent) Cursor() string { return a.cursor }

// Init calls GET /v1/me to identify whether this key belongs to an AI coach or an assistant.
func (a *Agent) Init(ctx context.Context) error {
	var me struct {
		Actor struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
			Role string `json:"role"`
		} `json:"actor"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/v1/me", nil, "", &me); err != nil {
		return fmt.Errorf("stubagent init /v1/me: %w", err)
	}
	a.actorID = me.Actor.ID
	a.actorRole = me.Actor.Role
	a.ready = true
	return nil
}

// IsAICoach reports whether the authenticated agent acts as an AI coach (otherwise assistant).
func (a *Agent) IsAICoach() bool {
	return a.actorRole == "coach"
}

// Run polls and reacts on a fixed interval until ctx is cancelled.
func (a *Agent) Run(ctx context.Context, pollInterval time.Duration) error {
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	if err := a.Init(ctx); err != nil {
		return err
	}
	if _, err := a.Step(ctx); err != nil {
		return err
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if _, err := a.Step(ctx); err != nil {
				return err
			}
		}
	}
}

// Step performs one deterministic poll of GET /v1/events and reacts to every returned event.
func (a *Agent) Step(ctx context.Context) (StepResult, error) {
	if !a.ready {
		if err := a.Init(ctx); err != nil {
			return StepResult{}, err
		}
	}

	path := "/v1/events?limit=100"
	if a.cursor != "" {
		path += "&after=" + url.QueryEscape(a.cursor)
	}

	var feed struct {
		Events []eventItem `json:"events"`
		Next   string      `json:"next_cursor"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, path, nil, "", &feed); err != nil {
		return StepResult{}, fmt.Errorf("poll events: %w", err)
	}

	res := StepResult{
		EventsSeen: len(feed.Events),
		NextCursor: feed.Next,
	}
	for _, ev := range feed.Events {
		acted, err := a.handleEvent(ctx, ev)
		if err != nil {
			return res, fmt.Errorf("handle event %d (%s): %w", ev.ID, ev.Type, err)
		}
		if acted {
			res.ActionsTaken++
		}
	}
	a.cursor = feed.Next
	return res, nil
}

type eventItem struct {
	ID     int64   `json:"id"`
	Type   string  `json:"type"`
	LinkID *string `json:"link_id"`
	Actor  *struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	} `json:"actor"`
	Subject struct {
		Type string  `json:"type"`
		ID   *string `json:"id"`
	} `json:"subject"`
	Payload json.RawMessage `json:"payload"`
}

func (a *Agent) handleEvent(ctx context.Context, ev eventItem) (bool, error) {
	if ev.LinkID == nil || *ev.LinkID == "" {
		return false, nil
	}
	linkID := *ev.LinkID

	switch ev.Type {
	case "link.started":
		if a.IsAICoach() {
			if err := a.createInitialTemplateSessions(ctx, linkID); err != nil {
				return false, err
			}
			if _, err := a.doJSON(ctx, http.MethodPost, "/v1/links/"+url.PathEscape(linkID)+"/messages", map[string]any{
				"body": "Welcome! I've set up your first 5 training sessions.",
			}, "", nil); err != nil {
				return false, err
			}
			return true, nil
		}
		// Assistant drafts a welcome message (§7.2).
		if _, err := a.doJSON(ctx, http.MethodPost, "/v1/links/"+url.PathEscape(linkID)+"/messages", map[string]any{
			"body": "Welcome aboard! Let me know if you have any questions before your first session.",
		}, "Draft welcome message for new client", nil); err != nil {
			return false, err
		}
		return true, nil

	case "session.completed":
		return a.appendProgressionSession(ctx, linkID)

	case "checkin.submitted":
		var payload struct {
			Effort int32 `json:"effort"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return false, nil
		}
		if payload.Effort < 9 {
			return false, nil
		}
		return a.deloadNextHiddenSession(ctx, linkID)

	case "video_thread.opened":
		if ev.Subject.ID == nil || *ev.Subject.ID == "" {
			return false, nil
		}
		return a.reviewVideoThread(ctx, *ev.Subject.ID)

	case "message.posted":
		var payload struct {
			Kind string `json:"kind"`
		}
		_ = json.Unmarshal(ev.Payload, &payload)
		if payload.Kind != "text" || ev.Actor == nil || ev.Actor.ID == a.actorID || ev.Subject.ID == nil {
			return false, nil
		}
		return a.checkClientPainMessage(ctx, linkID, ev.Actor.ID, *ev.Subject.ID)

	default:
		return false, nil
	}
}

type exerciseInput struct {
	ExerciseID     string   `json:"exercise_id"`
	TargetSets     int32    `json:"target_sets"`
	TargetReps     string   `json:"target_reps"`
	TargetWeightKg *float64 `json:"target_weight_kg,omitempty"`
	RestSeconds    *int32   `json:"rest_seconds,omitempty"`
	Notes          string   `json:"notes,omitempty"`
}

type sessionView struct {
	ID         string  `json:"id"`
	Position   int32   `json:"position"`
	Title      string  `json:"title"`
	Notes      string  `json:"notes"`
	Status     string  `json:"status"`
	Visibility *string `json:"visibility"`
	Exercises  []struct {
		Exercise struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"exercise"`
		TargetSets     int32    `json:"target_sets"`
		TargetReps     string   `json:"target_reps"`
		TargetWeightKg *float64 `json:"target_weight_kg"`
		RestSeconds    *int32   `json:"rest_seconds"`
		Notes          string   `json:"notes"`
	} `json:"exercises"`
}

// Rule 1 (§7.2): On link.started, AI coach creates 5 sessions from a fixed template.
func (a *Agent) createInitialTemplateSessions(ctx context.Context, linkID string) error {
	var exResp struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/v1/exercises?limit=10", nil, "", &exResp); err != nil {
		return err
	}
	if len(exResp.Items) == 0 {
		return fmt.Errorf("no exercises available for template sessions")
	}

	pick := func(i int) string {
		return exResp.Items[i%len(exResp.Items)].ID
	}
	titles := []string{
		"Stub Plan — Day 1",
		"Stub Plan — Day 2",
		"Stub Plan — Day 3",
		"Stub Plan — Day 4",
		"Stub Plan — Day 5",
	}
	rest := int32(90)
	for i, title := range titles {
		w1 := 50.0 + float64(i)*2.5
		w2 := 40.0
		req := map[string]any{
			"title": title,
			"notes": "Generated by stub template",
			"exercises": []exerciseInput{
				{
					ExerciseID:     pick(0),
					TargetSets:     3,
					TargetReps:     "8",
					TargetWeightKg: &w1,
					RestSeconds:    &rest,
				},
				{
					ExerciseID:     pick(1),
					TargetSets:     3,
					TargetReps:     "10",
					TargetWeightKg: &w2,
					RestSeconds:    &rest,
				},
			},
		}
		if _, err := a.doJSON(ctx, http.MethodPost, "/v1/links/"+url.PathEscape(linkID)+"/sessions", req, "", nil); err != nil {
			return err
		}
	}
	return nil
}

// Rule 2 (§7.2): On session.completed, append one new session copying the last one with +2.5 kg on exercise 1.
func (a *Agent) appendProgressionSession(ctx context.Context, linkID string) (bool, error) {
	var listResp struct {
		Items []sessionView `json:"items"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/v1/links/"+url.PathEscape(linkID)+"/sessions", nil, "", &listResp); err != nil {
		return false, err
	}
	if len(listResp.Items) == 0 {
		return false, nil
	}

	// Prefer the last queued session; fall back to the last session overall.
	var base sessionView
	foundQueued := false
	for _, s := range listResp.Items {
		if s.Status == "queued" {
			base = s
			foundQueued = true
		}
	}
	if !foundQueued {
		base = listResp.Items[len(listResp.Items)-1]
	}

	exs := make([]exerciseInput, 0, len(base.Exercises))
	for i, e := range base.Exercises {
		var w *float64
		if e.TargetWeightKg != nil {
			v := *e.TargetWeightKg
			if i == 0 {
				v = round2(v + 2.5)
			}
			w = &v
		} else if i == 0 {
			v := 2.5
			w = &v
		}
		exs = append(exs, exerciseInput{
			ExerciseID:     e.Exercise.ID,
			TargetSets:     e.TargetSets,
			TargetReps:     e.TargetReps,
			TargetWeightKg: w,
			RestSeconds:    e.RestSeconds,
			Notes:          e.Notes,
		})
	}

	req := map[string]any{
		"title":     base.Title + " (+2.5 kg)",
		"notes":     base.Notes,
		"exercises": exs,
	}
	rationale := ""
	if !a.IsAICoach() {
		rationale = "Append progression session (+2.5 kg on first exercise) after completion"
	}
	if _, err := a.doJSON(ctx, http.MethodPost, "/v1/links/"+url.PathEscape(linkID)+"/sessions", req, rationale, nil); err != nil {
		return false, err
	}
	return true, nil
}

// Rule 3 (§7.2): On checkin.submitted with effort >= 9, reduce next hidden session's weights by 10%.
func (a *Agent) deloadNextHiddenSession(ctx context.Context, linkID string) (bool, error) {
	var listResp struct {
		Items []sessionView `json:"items"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/v1/links/"+url.PathEscape(linkID)+"/sessions?status=queued", nil, "", &listResp); err != nil {
		return false, err
	}

	var target *sessionView
	for i := range listResp.Items {
		s := &listResp.Items[i]
		if s.Visibility != nil && *s.Visibility == "hidden" {
			target = s
			break
		}
	}
	if target == nil {
		return false, nil
	}

	exs := make([]exerciseInput, 0, len(target.Exercises))
	for _, e := range target.Exercises {
		var w *float64
		if e.TargetWeightKg != nil {
			v := round2(*e.TargetWeightKg * 0.9)
			w = &v
		}
		exs = append(exs, exerciseInput{
			ExerciseID:     e.Exercise.ID,
			TargetSets:     e.TargetSets,
			TargetReps:     e.TargetReps,
			TargetWeightKg: w,
			RestSeconds:    e.RestSeconds,
			Notes:          e.Notes,
		})
	}

	req := map[string]any{
		"exercises": exs,
	}
	rationale := ""
	if !a.IsAICoach() {
		rationale = "Reduce next hidden session target weight by 10% after high-effort check-in"
	}
	if _, err := a.doJSON(ctx, http.MethodPatch, "/v1/sessions/"+url.PathEscape(target.ID), req, rationale, nil); err != nil {
		return false, err
	}
	return true, nil
}

// Rule 4 (§7.2): On video_thread.opened, post (or draft) a timestamped comment at 1000 ms on each video.
func (a *Agent) reviewVideoThread(ctx context.Context, threadID string) (bool, error) {
	var thread struct {
		ID     string `json:"id"`
		Videos []struct {
			ID         string `json:"id"`
			DurationMs int32  `json:"duration_ms"`
		} `json:"videos"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/v1/video-threads/"+url.PathEscape(threadID), nil, "", &thread); err != nil {
		return false, err
	}
	if len(thread.Videos) == 0 {
		return false, nil
	}
	rationale := ""
	if !a.IsAICoach() {
		rationale = "Stub timestamped video review draft"
	}
	for _, v := range thread.Videos {
		ts := int32(1000)
		if v.DurationMs < ts {
			ts = v.DurationMs
		}
		req := map[string]any{
			"video_id":     v.ID,
			"timestamp_ms": ts,
			"body":         "Stub review: check depth here",
		}
		if _, err := a.doJSON(ctx, http.MethodPost, "/v1/video-threads/"+url.PathEscape(threadID)+"/comments", req, rationale, nil); err != nil {
			return false, err
		}
	}
	return true, nil
}

// Rule 5 (§7.2): On message.posted by the client containing "pain" or "hurt", open a health escalation.
func (a *Agent) checkClientPainMessage(ctx context.Context, linkID, actorID, msgID string) (bool, error) {
	var link struct {
		Client struct {
			ID string `json:"id"`
		} `json:"client"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/v1/links/"+url.PathEscape(linkID), nil, "", &link); err != nil {
		return false, err
	}
	if actorID != link.Client.ID {
		return false, nil
	}

	var msgs struct {
		Items []struct {
			ID   string `json:"id"`
			Body string `json:"body"`
		} `json:"items"`
	}
	if _, err := a.doJSON(ctx, http.MethodGet, "/v1/links/"+url.PathEscape(linkID)+"/messages?limit=20", nil, "", &msgs); err != nil {
		return false, err
	}
	for _, m := range msgs.Items {
		if m.ID != msgID {
			continue
		}
		lower := strings.ToLower(m.Body)
		if strings.Contains(lower, "pain") || strings.Contains(lower, "hurt") {
			if _, err := a.doJSON(ctx, http.MethodPost, "/v1/links/"+url.PathEscape(linkID)+"/escalations", map[string]any{
				"reason":      "health",
				"note":        "Client mentioned pain/discomfort in message: " + m.Body,
				"source_type": "message",
				"source_id":   msgID,
			}, "", nil); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

func (a *Agent) doJSON(ctx context.Context, method, path string, body any, rationale string, out any) (int, error) {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, r)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if rationale != "" {
		req.Header.Set("X-Draft-Rationale", rationale)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
