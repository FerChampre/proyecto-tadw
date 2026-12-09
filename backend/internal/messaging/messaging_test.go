package messaging

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"dcic-flix26/backend/internal/state"
)

func TestBackoffCapsAndResets(t *testing.T) {
	backoff := NewBackoff(5 * time.Second)
	expected := []time.Duration{
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		5 * time.Second,
		5 * time.Second,
	}
	for i, exp := range expected {
		if got := backoff.Next(); got != exp {
			t.Fatalf("step %d: expected %v, got %v", i, exp, got)
		}
	}

	backoff.Reset()
	if got := backoff.Next(); got != time.Second {
		t.Fatalf("expected reset delay 1s, got %v", got)
	}
}

func TestSleepCancelsOnContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if Sleep(ctx, 5*time.Second) {
		t.Fatalf("expected Sleep to return false when canceled")
	}
}

func TestHandleStateMessageValidationAndProgression(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	tracker := state.NewTracker()

	invalidPayloads := []string{
		`not-json`,
		`{"message_id":"1","schema_version":1,"state":"curation_started"} trailing`,
		`{"message_id":"1","schema_version":2,"state":"curation_started"}`,
		`{"message_id":"1","schema_version":true,"state":"curation_started"}`,
		`{"message_id":"1","schema_version":1.0,"state":"curation_started"}`,
		`{"message_id":"1","schema_version":1,"state":"initializing"}`,
		`{"message_id":"1","schema_version":1,"state":"unknown"}`,
	}
	for _, payload := range invalidPayloads {
		if err := HandleStateMessage([]byte(payload), tracker, logger); err == nil {
			t.Fatalf("expected error for payload %s", payload)
		}
	}
	if tracker.Current() != state.Initializing {
		t.Fatalf("expected tracker to remain initializing, got %s", tracker.Current())
	}

	valid := []struct {
		payload string
		want    state.State
	}{
		{`{"message_id":"m1","schema_version":1,"emitted_by":"sanitizer","emitted_at":"2026-12-01T14:00:00Z","state":"curation_started"}`, state.CurationStarted},
		{`{"message_id":"m2","schema_version":1,"emitted_by":"sanitizer","emitted_at":"2026-12-01T14:03:00Z","state":"curation_finished"}`, state.CurationFinished},
		{`{"message_id":"m3","schema_version":1,"emitted_by":"recommender","emitted_at":"2026-12-01T14:04:00Z","state":"indexed"}`, state.Indexed},
	}
	for _, tc := range valid {
		if err := HandleStateMessage([]byte(tc.payload), tracker, logger); err != nil {
			t.Fatalf("unexpected error for %s: %v", tc.payload, err)
		}
		if tracker.Current() != tc.want {
			t.Fatalf("expected %s, got %s", tc.want, tracker.Current())
		}
	}
}

func TestBuildReviewSubmittedMessage(t *testing.T) {
	submittedAt := time.Date(2026, 12, 5, 18, 30, 0, 0, time.FixedZone("ART", -3*3600))
	raw, err := BuildReviewSubmittedMessage(ReviewSubmittedEvent{
		MessageID:   "550e8400-e29b-41d4-a716-446655440000",
		MovieID:     "573a13a4f29313caabd10527",
		UserID:      "usr_0042",
		UserName:    "Ana Perez",
		UserEmail:   "ana@example.com",
		Rating:      5,
		Comment:     "Great film",
		SubmittedAt: submittedAt,
	}, submittedAt)
	if err != nil {
		t.Fatalf("unexpected marshal error: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	if decoded["schema_version"] != float64(1) {
		t.Fatalf("expected schema_version 1, got %v", decoded["schema_version"])
	}
	if decoded["emitted_by"] != "backend" {
		t.Fatalf("expected emitted_by backend, got %v", decoded["emitted_by"])
	}
	if decoded["submitted_at"] != "2026-12-05T21:30:00Z" {
		t.Fatalf("expected UTC submitted_at, got %v", decoded["submitted_at"])
	}
	if decoded["emitted_at"] != "2026-12-05T21:30:00Z" {
		t.Fatalf("expected UTC emitted_at, got %v", decoded["emitted_at"])
	}
	if decoded["user_email"] != "ana@example.com" {
		t.Fatalf("expected user_email in message payload, got %v", decoded["user_email"])
	}
}

func TestBuildReviewSubmittedMessageMillisecondPrecision(t *testing.T) {
	tz := time.FixedZone("ART", -3*3600)
	first := time.Date(2026, 12, 5, 18, 30, 0, 123_456_789, tz)
	second := time.Date(2026, 12, 5, 18, 30, 0, 456_789_000, tz)

	raw1, err := BuildReviewSubmittedMessage(ReviewSubmittedEvent{
		MessageID:   "m1",
		MovieID:     "573a13a4f29313caabd10527",
		UserID:      "usr_0042",
		UserName:    "Ana Perez",
		UserEmail:   "ana@example.com",
		Rating:      4,
		Comment:     "First",
		SubmittedAt: first,
	}, first)
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}

	raw2, err := BuildReviewSubmittedMessage(ReviewSubmittedEvent{
		MessageID:   "m2",
		MovieID:     "573a13a4f29313caabd10527",
		UserID:      "usr_0042",
		UserName:    "Ana Perez",
		UserEmail:   "ana@example.com",
		Rating:      5,
		Comment:     "Second",
		SubmittedAt: second,
	}, second)
	if err != nil {
		t.Fatalf("marshal second: %v", err)
	}

	var decoded1, decoded2 map[string]any
	if err := json.Unmarshal(raw1, &decoded1); err != nil {
		t.Fatalf("unmarshal first: %v", err)
	}
	if err := json.Unmarshal(raw2, &decoded2); err != nil {
		t.Fatalf("unmarshal second: %v", err)
	}

	if decoded1["submitted_at"] != "2026-12-05T21:30:00.123Z" || decoded1["emitted_at"] != "2026-12-05T21:30:00.123Z" {
		t.Fatalf("expected truncated millisecond UTC timestamps, got submitted_at=%v emitted_at=%v", decoded1["submitted_at"], decoded1["emitted_at"])
	}
	if decoded2["submitted_at"] != "2026-12-05T21:30:00.456Z" {
		t.Fatalf("expected second submitted_at .456Z, got %v", decoded2["submitted_at"])
	}
	if decoded1["submitted_at"] == decoded2["submitted_at"] {
		t.Fatalf("expected sub-second events to remain distinct")
	}
}

func TestAMQPReviewSubmittedPublisherUnreachableBroker(t *testing.T) {
	publisher := NewAMQPReviewSubmittedPublisher("amqp://app:app@127.0.0.1:1/", 200*time.Millisecond)
	defer publisher.Close()

	err := publisher.PublishReviewSubmitted(context.Background(), ReviewSubmittedEvent{
		MessageID:   "550e8400-e29b-41d4-a716-446655440000",
		MovieID:     "573a13a4f29313caabd10527",
		UserID:      "usr_0042",
		UserName:    "Ana Perez",
		UserEmail:   "ana@example.com",
		Rating:      4,
		Comment:     "Solid",
		SubmittedAt: time.Now().UTC(),
	})
	if err == nil {
		t.Fatalf("expected error publishing to unreachable broker")
	}
}
