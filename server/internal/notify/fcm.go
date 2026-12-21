package notify

import (
	"context"
	"fmt"
	"strconv"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
)

// FCM sends push notifications via Firebase Cloud Messaging (dev and prod environments).
type FCM struct {
	client *messaging.Client
}

// NewFCM initializes an FCM messaging client for projectID.
func NewFCM(ctx context.Context, projectID string) (*FCM, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID})
	if err != nil {
		return nil, fmt.Errorf("init firebase app for fcm: %w", err)
	}
	client, err := app.Messaging(ctx)
	if err != nil {
		return nil, fmt.Errorf("init fcm client: %w", err)
	}
	return &FCM{client: client}, nil
}

// Send delivers msg to all registered FCM tokens for actorID.
// When tokens is empty, Send is a no-op.
func (f *FCM) Send(ctx context.Context, _ string, tokens []string, msg Message) error {
	if len(tokens) == 0 {
		return nil
	}
	data := map[string]string{
		"type":     msg.Type,
		"event_id": strconv.FormatInt(msg.EventID, 10),
		"link_id":  msg.LinkID,
	}
	_, err := f.client.SendEachForMulticast(ctx, &messaging.MulticastMessage{
		//lint:ignore SA1019 devices.fcm_token stores FCM registration tokens per docs/spec/03-data-model.md
		Tokens: tokens,
		Notification: &messaging.Notification{
			Title: msg.Title,
		},
		Data: data,
	})
	if err != nil {
		return fmt.Errorf("fcm multicast send: %w", err)
	}
	return nil
}
