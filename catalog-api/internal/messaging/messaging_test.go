package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"dcic-flix26/catalog-api/internal/logging"
	"dcic-flix26/catalog-api/internal/repository"
	"dcic-flix26/catalog-api/internal/state"
)

type fakeDelivery struct {
	body       []byte
	mu         sync.Mutex
	ackCount   int
	nackCount  int
	lastRequeue bool
}

func (fake *fakeDelivery) Body() []byte { return fake.body }
func (fake *fakeDelivery) Ack(_ bool) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.ackCount++
	return nil
}
func (fake *fakeDelivery) Nack(_ bool, requeue bool) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.nackCount++
	fake.lastRequeue = requeue
	return nil
}

type fakeReviewWriter struct {
	mu            sync.Mutex
	existsResults []bool
	existsErrs    []error
	upsertResults []bool
	upsertErrs    []error
	upsertCalls   int
	lastInput     repository.ReviewUpsertInput
}

func (fake *fakeReviewWriter) MovieExists(_ context.Context, _ bson.ObjectID) (bool, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	var result bool
	if len(fake.existsResults) > 0 {
		result = fake.existsResults[0]
		if len(fake.existsResults) > 1 {
			fake.existsResults = fake.existsResults[1:]
		}
	}
	var err error
	if len(fake.existsErrs) > 0 {
		err = fake.existsErrs[0]
		if len(fake.existsErrs) > 1 {
			fake.existsErrs = fake.existsErrs[1:]
		} else {
			fake.existsErrs = nil
		}
	}
	return result, err
}

func (fake *fakeReviewWriter) UpsertReview(_ context.Context, input repository.ReviewUpsertInput) (bool, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.upsertCalls++
	fake.lastInput = input
	var result bool
	if len(fake.upsertResults) > 0 {
		result = fake.upsertResults[0]
		if len(fake.upsertResults) > 1 {
			fake.upsertResults = fake.upsertResults[1:]
		}
	}
	var err error
	if len(fake.upsertErrs) > 0 {
		err = fake.upsertErrs[0]
		if len(fake.upsertErrs) > 1 {
			fake.upsertErrs = fake.upsertErrs[1:]
		} else {
			fake.upsertErrs = nil
		}
	}
	return result, err
}

type fakePublisher struct {
	mu     sync.Mutex
	events []ReviewStoredEvent
	errs   []error
}

func (fake *fakePublisher) PublishReviewStored(_ context.Context, event ReviewStoredEvent) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.errs) > 0 {
		err := fake.errs[0]
		if len(fake.errs) > 1 {
			fake.errs = fake.errs[1:]
		} else {
			fake.errs = nil
		}
		if err != nil {
			return err
		}
	}
	fake.events = append(fake.events, event)
	return nil
}

func discardLogger() *slog.Logger {
	return logging.New(io.Discard)
}

func validReviewPayload() []byte {
	return []byte(`{
		"message_id": "msg-123",
		"schema_version": 1,
		"emitted_by": "backend",
		"emitted_at": "2026-12-01T15:00:00Z",
		"movie_id": "573a13a4f29313caabd10527",
		"user_id": "usr_0042",
		"user_name": "Alice",
		"user_email": "alice@example.com",
		"rating": 5,
		"comment": "  Great cinema!  ",
		"submitted_at": "2026-12-01T14:59:58Z"
	}`)
}

func TestBackoff(t *testing.T) {
	backoff := NewBackoff(5 * time.Second)
	got := []time.Duration{backoff.Next(), backoff.Next(), backoff.Next(), backoff.Next()}
	want := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("step %d: got %v, want %v", index, got[index], want[index])
		}
	}
	backoff.Reset()
	if backoff.Next() != time.Second {
		t.Fatalf("expected reset to 1s")
	}
}

func TestHandleStateMessage_TransitionsAndReplaySafety(t *testing.T) {
	tracker := state.NewTracker()
	logger := discardLogger()

	// Invalid payloads should return error and keep state initializing.
	if err := HandleStateMessage([]byte(`not-json`), tracker, logger); err == nil {
		t.Fatalf("expected error for malformed JSON")
	}
	if err := HandleStateMessage([]byte(`{"message_id":"1","schema_version":2,"state":"indexed"}`), tracker, logger); err == nil {
		t.Fatalf("expected error for unsupported schema_version")
	}
	if err := HandleStateMessage([]byte(`{"message_id":"2","schema_version":1,"state":"initializing"}`), tracker, logger); err == nil {
		t.Fatalf("expected error for unpublished initializing state")
	}
	if tracker.Current() != state.Initializing {
		t.Fatalf("expected state to remain initializing, got %s", tracker.Current())
	}

	// Valid Cold Start progression.
	if err := HandleStateMessage([]byte(`{"message_id":"id-1","schema_version":1,"emitted_by":"sanitizer","state":"curation_started"}`), tracker, logger); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := HandleStateMessage([]byte(`{"message_id":"id-2","schema_version":1,"emitted_by":"sanitizer","state":"curation_finished"}`), tracker, logger); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := HandleStateMessage([]byte(`{"message_id":"id-3","schema_version":1,"emitted_by":"recommender","state":"indexed"}`), tracker, logger); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Drain notify channel before reconnect replay.
	select {
	case <-tracker.Notify():
	default:
	}

	// Replay from stream offset "first" after reconnect.
	_ = HandleStateMessage([]byte(`{"message_id":"id-1","schema_version":1,"emitted_by":"sanitizer","state":"curation_started"}`), tracker, logger)
	_ = HandleStateMessage([]byte(`{"message_id":"id-2","schema_version":1,"emitted_by":"sanitizer","state":"curation_finished"}`), tracker, logger)
	_ = HandleStateMessage([]byte(`{"message_id":"id-3","schema_version":1,"emitted_by":"recommender","state":"indexed"}`), tracker, logger)

	if tracker.Current() != state.Indexed {
		t.Fatalf("expected state indexed after replay, got %s", tracker.Current())
	}
	select {
	case <-tracker.Notify():
		t.Fatalf("expected zero state flap notifications on replay")
	default:
	}
}

func TestParseAndValidateReview(t *testing.T) {
	parsedInput, err := ParseAndValidateReview(validReviewPayload())
	if err != nil {
		t.Fatalf("expected valid payload, got %v", err)
	}
	if parsedInput.Comment != "Great cinema!" || parsedInput.Rating != 5 || parsedInput.UserID != "usr_0042" {
		t.Fatalf("unexpected parsed input: %+v", parsedInput)
	}

	subSecondPayload := strings.Replace(string(validReviewPayload()), "2026-12-01T14:59:58Z", "2026-12-01T14:59:58.123Z", 1)
	parsedSubSec, err := ParseAndValidateReview([]byte(subSecondPayload))
	if err != nil {
		t.Fatalf("expected valid millisecond payload, got %v", err)
	}
	if !parsedSubSec.SubmittedAt.Equal(time.Date(2026, 12, 1, 14, 59, 58, 123_000_000, time.UTC)) {
		t.Fatalf("expected millisecond precision preserved, got %v", parsedSubSec.SubmittedAt)
	}

	invalidPayloads := map[string]string{
		"malformed_json":        `{broken`,
		"schema_v2":             `{"schema_version":2,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0042","user_name":"A","user_email":"a@b.c","rating":4,"comment":"ok","submitted_at":"2026-12-01T14:59:58Z"}`,
		"bad_movie_id_upper":    `{"schema_version":1,"movie_id":"573A13A4F29313CAABD10527","user_id":"usr_0042","user_name":"A","user_email":"a@b.c","rating":4,"comment":"ok","submitted_at":"2026-12-01T14:59:58Z"}`,
		"anonymous_user":        `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0000","user_name":"A","user_email":"a@b.c","rating":4,"comment":"ok","submitted_at":"2026-12-01T14:59:58Z"}`,
		"out_of_range_user":     `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_2001","user_name":"A","user_email":"a@b.c","rating":4,"comment":"ok","submitted_at":"2026-12-01T14:59:58Z"}`,
		"float_rating":          `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0042","user_name":"A","user_email":"a@b.c","rating":4.5,"comment":"ok","submitted_at":"2026-12-01T14:59:58Z"}`,
		"rating_6":              `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0042","user_name":"A","user_email":"a@b.c","rating":6,"comment":"ok","submitted_at":"2026-12-01T14:59:58Z"}`,
		"empty_comment":         `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0042","user_name":"A","user_email":"a@b.c","rating":4,"comment":"   ","submitted_at":"2026-12-01T14:59:58Z"}`,
		"comment_over_2000":     `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0042","user_name":"A","user_email":"a@b.c","rating":4,"comment":"` + strings.Repeat("a", 2001) + `","submitted_at":"2026-12-01T14:59:58Z"}`,
		"invalid_submitted_at":  `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0042","user_name":"A","user_email":"a@b.c","rating":4,"comment":"ok","submitted_at":"yesterday"}`,
		"missing_user_email":    `{"schema_version":1,"movie_id":"573a13a4f29313caabd10527","user_id":"usr_0042","user_name":"A","user_email":"","rating":4,"comment":"ok","submitted_at":"2026-12-01T14:59:58Z"}`,
	}

	for name, raw := range invalidPayloads {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseAndValidateReview([]byte(raw)); err == nil {
				t.Fatalf("expected validation error for %s", name)
			}
		})
	}
}

func TestReviewProcessor_PermanentErrorsGoToDLQ(t *testing.T) {
	t.Run("invalid_payload", func(t *testing.T) {
		repo := &fakeReviewWriter{existsResults: []bool{true}}
		processor := NewReviewProcessor(repo, &fakePublisher{}, time.Second, discardLogger())
		delivery := &fakeDelivery{body: []byte(`{invalid`)}

		processor.Process(context.Background(), delivery)
		if delivery.nackCount != 1 || delivery.lastRequeue || delivery.ackCount != 0 {
			t.Fatalf("expected single nack(requeue=false), got ack=%d nack=%d requeue=%v", delivery.ackCount, delivery.nackCount, delivery.lastRequeue)
		}
	})

	t.Run("missing_movie", func(t *testing.T) {
		repo := &fakeReviewWriter{existsResults: []bool{false}}
		processor := NewReviewProcessor(repo, &fakePublisher{}, time.Second, discardLogger())
		delivery := &fakeDelivery{body: validReviewPayload()}

		processor.Process(context.Background(), delivery)
		if delivery.nackCount != 1 || delivery.lastRequeue || delivery.ackCount != 0 || repo.upsertCalls != 0 {
			t.Fatalf("expected DLQ nack without upsert, got ack=%d nack=%d upsert=%d", delivery.ackCount, delivery.nackCount, repo.upsertCalls)
		}
	})
}

func TestReviewProcessor_TransientErrorRetriesThenAcks(t *testing.T) {
	repo := &fakeReviewWriter{
		existsResults: []bool{true},
		upsertErrs:    []error{errors.New("mongo timeout"), errors.New("mongo reset")},
		upsertResults: []bool{true},
	}
	publisher := &fakePublisher{}
	processor := NewReviewProcessor(repo, publisher, 4*time.Second, discardLogger())
	var delays []time.Duration
	processor.sleep = func(_ context.Context, delay time.Duration) bool {
		delays = append(delays, delay)
		return true
	}

	delivery := &fakeDelivery{body: validReviewPayload()}
	processor.Process(context.Background(), delivery)

	if delivery.ackCount != 1 || delivery.nackCount != 0 {
		t.Fatalf("expected ack after recovery, got ack=%d nack=%d", delivery.ackCount, delivery.nackCount)
	}
	if repo.upsertCalls != 3 {
		t.Fatalf("expected 3 upsert attempts, got %d", repo.upsertCalls)
	}
	if len(delays) != 2 || delays[0] != time.Second || delays[1] != 2*time.Second {
		t.Fatalf("expected exponential backoff [1s 2s], got %v", delays)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("expected 1 review.stored event published after effective upsert, got %d", len(publisher.events))
	}
}

func TestReviewProcessor_CancellationAbortsRetryWithoutAckOrNack(t *testing.T) {
	repo := &fakeReviewWriter{
		existsResults: []bool{true},
		upsertErrs:    []error{errors.New("mongo down")},
	}
	processor := NewReviewProcessor(repo, &fakePublisher{}, 4*time.Second, discardLogger())
	ctx, cancel := context.WithCancel(context.Background())
	processor.sleep = func(_ context.Context, _ time.Duration) bool {
		cancel()
		return false
	}

	delivery := &fakeDelivery{body: validReviewPayload()}
	processor.Process(ctx, delivery)

	if delivery.ackCount != 0 || delivery.nackCount != 0 {
		t.Fatalf("expected neither ack nor nack when context canceled mid-retry, got ack=%d nack=%d", delivery.ackCount, delivery.nackCount)
	}
}

func TestReviewProcessor_PublishReviewStored(t *testing.T) {
	t.Run("publishes_on_change_with_retry", func(t *testing.T) {
		repo := &fakeReviewWriter{
			existsResults: []bool{true},
			upsertResults: []bool{true},
		}
		publisher := &fakePublisher{errs: []error{errors.New("transient broker timeout")}}
		processor := NewReviewProcessor(repo, publisher, 2*time.Second, discardLogger())
		processor.sleep = func(_ context.Context, _ time.Duration) bool { return true }

		delivery := &fakeDelivery{body: validReviewPayload()}
		processor.Process(context.Background(), delivery)

		if delivery.ackCount != 1 {
			t.Fatalf("expected ack after publisher recovery, got %d", delivery.ackCount)
		}
		if len(publisher.events) != 1 {
			t.Fatalf("expected 1 review.stored event, got %d", len(publisher.events))
		}
		if repo.upsertCalls != 1 {
			t.Fatalf("expected upsert NOT re-run during publish retry, got %d calls", repo.upsertCalls)
		}
	})

	t.Run("skips_publish_on_obsolete_duplicate", func(t *testing.T) {
		repo := &fakeReviewWriter{
			existsResults: []bool{true},
			upsertResults: []bool{false},
		}
		publisher := &fakePublisher{}
		processor := NewReviewProcessor(repo, publisher, 2*time.Second, discardLogger())

		delivery := &fakeDelivery{body: validReviewPayload()}
		processor.Process(context.Background(), delivery)

		if delivery.ackCount != 1 {
			t.Fatalf("expected ack for obsolete duplicate, got %d", delivery.ackCount)
		}
		if len(publisher.events) != 0 {
			t.Fatalf("expected no review.stored event when upsert made no change, got %d", len(publisher.events))
		}
	})

	t.Run("redelivers_publish_after_crash_between_upsert_and_confirm", func(t *testing.T) {
		repo := &fakeReviewWriter{
			existsResults: []bool{true, true},
			upsertResults: []bool{true, true},
		}
		publisher := &fakePublisher{
			errs: []error{errors.New("broker crashed before confirm")},
		}
		processor := NewReviewProcessor(repo, publisher, 2*time.Second, discardLogger())
		ctxCrash, cancelCrash := context.WithCancel(context.Background())
		processor.sleep = func(_ context.Context, _ time.Duration) bool {
			cancelCrash()
			return false
		}

		delivery1 := &fakeDelivery{body: validReviewPayload()}
		processor.Process(ctxCrash, delivery1)
		if delivery1.ackCount != 0 || len(publisher.events) != 0 {
			t.Fatalf("expected no ack or published event when interrupted before confirm")
		}

		// Redelivery after process recovery sees matching stored state and completes publish + ack.
		delivery2 := &fakeDelivery{body: validReviewPayload()}
		processor.Process(context.Background(), delivery2)
		if delivery2.ackCount != 1 || len(publisher.events) != 1 || repo.upsertCalls != 2 {
			t.Fatalf("expected redelivery to publish once and ack, got ack=%d events=%d upserts=%d", delivery2.ackCount, len(publisher.events), repo.upsertCalls)
		}
	})

	t.Run("build_review_stored_payload_contract", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 15, 5, 0, 0, time.UTC)
		raw, err := BuildReviewStoredMessage(ReviewStoredEvent{
			MovieID: "573a13a4f29313caabd10527",
			UserID:  "usr_0042",
			Rating:  5,
			Date:    time.Date(2026, 12, 1, 14, 59, 58, 0, time.UTC),
		}, now)
		if err != nil {
			t.Fatalf("marshal error: %v", err)
		}
		var payloadMap map[string]any
		if err := json.Unmarshal(raw, &payloadMap); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if payloadMap["schema_version"] != float64(1) || payloadMap["emitted_by"] != "catalog-api" || payloadMap["movie_id"] != "573a13a4f29313caabd10527" || payloadMap["user_id"] != "usr_0042" || payloadMap["rating"] != float64(5) || payloadMap["date"] != "2026-12-01T14:59:58Z" || payloadMap["emitted_at"] != "2026-12-01T15:05:00Z" || payloadMap["message_id"] == "" {
			t.Fatalf("unexpected review.stored payload: %v", payloadMap)
		}

		nowSub := time.Date(2026, 12, 1, 15, 5, 0, 987_654_321, time.UTC)
		dateSub := time.Date(2026, 12, 1, 14, 59, 58, 123_456_789, time.UTC)
		rawSub, err := BuildReviewStoredMessage(ReviewStoredEvent{
			MovieID: "573a13a4f29313caabd10527",
			UserID:  "usr_0042",
			Rating:  5,
			Date:    dateSub,
		}, nowSub)
		if err != nil {
			t.Fatalf("marshal sub-second error: %v", err)
		}
		var subMap map[string]any
		if err := json.Unmarshal(rawSub, &subMap); err != nil {
			t.Fatalf("unmarshal sub-second error: %v", err)
		}
		if subMap["date"] != "2026-12-01T14:59:58.123Z" || subMap["emitted_at"] != "2026-12-01T15:05:00.987Z" {
			t.Fatalf("expected 3-decimal millisecond timestamps, got date=%v emitted_at=%v", subMap["date"], subMap["emitted_at"])
		}
	})
}
