package notify

import (
	"context"
	"log/slog"
	"sync"
)

// Message is the minimal push notification payload (docs/spec/06-events.md §6.5).
// Payloads carry only type, event_id, link_id, and a short title; apps fetch details via the API.
type Message struct {
	Type    string `json:"type"`
	EventID int64  `json:"event_id"`
	LinkID  string `json:"link_id"`
	Title   string `json:"title"`
}

// Notifier delivers push notifications to a human actor's registered devices.
type Notifier interface {
	Send(ctx context.Context, actorID string, tokens []string, msg Message) error
}

// Log records push notifications as structured JSON log entries (local environment).
type Log struct {
	Logger *slog.Logger
}

// Send logs the notification attempt without making network calls.
func (l *Log) Send(_ context.Context, actorID string, tokens []string, msg Message) error {
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("push notification",
		"actor_id", actorID,
		"device_count", len(tokens),
		"type", msg.Type,
		"event_id", msg.EventID,
		"link_id", msg.LinkID,
		"title", msg.Title,
	)
	return nil
}

// RecordedPush captures a single Send call in tests.
type RecordedPush struct {
	ActorID string
	Tokens  []string
	Message Message
}

// Recorder stores push notifications in memory for test assertions (docs/spec/02-architecture.md §2.4).
type Recorder struct {
	mu     sync.Mutex
	pushes []RecordedPush
}

// NewRecorder creates an empty thread-safe push Recorder.
func NewRecorder() *Recorder {
	return &Recorder{}
}

// Send records the push notification.
func (r *Recorder) Send(_ context.Context, actorID string, tokens []string, msg Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := append([]string(nil), tokens...)
	r.pushes = append(r.pushes, RecordedPush{
		ActorID: actorID,
		Tokens:  cp,
		Message: msg,
	})
	return nil
}

// All returns a snapshot of all recorded pushes.
func (r *Recorder) All() []RecordedPush {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecordedPush, len(r.pushes))
	copy(out, r.pushes)
	return out
}

// ForActor returns all recorded pushes addressed to actorID.
func (r *Recorder) ForActor(actorID string) []RecordedPush {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []RecordedPush
	for _, p := range r.pushes {
		if p.ActorID == actorID {
			out = append(out, p)
		}
	}
	return out
}

// Reset clears all recorded pushes.
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pushes = nil
}
