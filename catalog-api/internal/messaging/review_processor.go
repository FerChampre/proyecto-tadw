package messaging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.mongodb.org/mongo-driver/v2/bson"

	"dcic-flix26/catalog-api/internal/normalizer"
	"dcic-flix26/catalog-api/internal/repository"
)

// Delivery abstracts AMQP message acknowledgment for unit testing.
type Delivery interface {
	Body() []byte
	Ack(multiple bool) error
	Nack(multiple, requeue bool) error
}

type amqpDelivery struct {
	raw amqp.Delivery
}

func (delivery amqpDelivery) Body() []byte                     { return delivery.raw.Body }
func (delivery amqpDelivery) Ack(multiple bool) error          { return delivery.raw.Ack(multiple) }
func (delivery amqpDelivery) Nack(multiple, requeue bool) error { return delivery.raw.Nack(multiple, requeue) }

// ReviewStoredEvent represents the review.stored message payload.
type ReviewStoredEvent struct {
	MovieID string    `json:"movie_id"`
	UserID  string    `json:"user_id"`
	Rating  int       `json:"rating"`
	Date    time.Time `json:"date"`
}

// ReviewStoredPublisher publishes review.stored notifications.
type ReviewStoredPublisher interface {
	PublishReviewStored(ctx context.Context, event ReviewStoredEvent) error
}

type strictInt struct {
	val int
}

func (target *strictInt) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || strings.ContainsAny(trimmed, ".eE\"truefalsenull") {
		return fmt.Errorf("expected integer, got %s", trimmed)
	}
	parsedInt, err := strconv.Atoi(trimmed)
	if err != nil {
		return err
	}
	target.val = parsedInt
	return nil
}

type reviewSubmittedEnvelope struct {
	MessageID     string     `json:"message_id"`
	SchemaVersion *strictInt `json:"schema_version"`
	EmittedBy     string     `json:"emitted_by"`
	EmittedAt     string     `json:"emitted_at"`
	MovieID       string     `json:"movie_id"`
	UserID        string     `json:"user_id"`
	UserName      string     `json:"user_name"`
	UserEmail     string     `json:"user_email"`
	Rating        *strictInt `json:"rating"`
	Comment       *string    `json:"comment"`
	SubmittedAt   string     `json:"submitted_at"`
}

// ParseAndValidateReview validates a review.submitted message payload strictly.
func ParseAndValidateReview(body []byte) (repository.ReviewUpsertInput, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var envelope reviewSubmittedEnvelope
	if err := decoder.Decode(&envelope); err != nil {
		return repository.ReviewUpsertInput{}, fmt.Errorf("invalid JSON: %w", err)
	}
	// Ensure no trailing non-whitespace tokens exist.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return repository.ReviewUpsertInput{}, fmt.Errorf("unexpected trailing JSON data")
	}

	if envelope.SchemaVersion == nil || envelope.SchemaVersion.val != 1 {
		return repository.ReviewUpsertInput{}, fmt.Errorf("unsupported schema_version")
	}
	if !normalizer.IsValidHexID(envelope.MovieID) {
		return repository.ReviewUpsertInput{}, fmt.Errorf("invalid movie_id %q", envelope.MovieID)
	}
	movieObjectID, err := bson.ObjectIDFromHex(envelope.MovieID)
	if err != nil {
		return repository.ReviewUpsertInput{}, fmt.Errorf("invalid movie_id hex: %w", err)
	}
	if !normalizer.IsValidUserID(envelope.UserID) {
		return repository.ReviewUpsertInput{}, fmt.Errorf("invalid user_id %q", envelope.UserID)
	}
	if strings.TrimSpace(envelope.UserName) == "" {
		return repository.ReviewUpsertInput{}, fmt.Errorf("empty user_name")
	}
	if strings.TrimSpace(envelope.UserEmail) == "" {
		return repository.ReviewUpsertInput{}, fmt.Errorf("empty user_email")
	}
	if envelope.Rating == nil || envelope.Rating.val < 1 || envelope.Rating.val > 5 {
		return repository.ReviewUpsertInput{}, fmt.Errorf("rating out of range 1..5")
	}
	if envelope.Comment == nil {
		return repository.ReviewUpsertInput{}, fmt.Errorf("missing comment")
	}
	trimmedComment := strings.TrimSpace(*envelope.Comment)
	commentLen := utf8.RuneCountInString(trimmedComment)
	if commentLen < 1 || commentLen > 2000 {
		return repository.ReviewUpsertInput{}, fmt.Errorf("comment length %d out of range 1..2000", commentLen)
	}
	submittedAt, err := parseISOUTC(envelope.SubmittedAt)
	if err != nil {
		return repository.ReviewUpsertInput{}, fmt.Errorf("invalid submitted_at: %w", err)
	}

	return repository.ReviewUpsertInput{
		MovieID:     movieObjectID,
		UserID:      envelope.UserID,
		UserName:    envelope.UserName,
		UserEmail:   envelope.UserEmail,
		Rating:      envelope.Rating.val,
		Comment:     trimmedComment,
		SubmittedAt: submittedAt,
	}, nil
}

func parseISOUTC(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsedTime, err := time.Parse(layout, trimmed); err == nil {
			return parsedTime.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("not RFC3339")
}

// ReviewProcessor validates, persists idempotently, publishes review.stored whenever the persisted
// review state matches the delivery (including redeliveries after publish failure), and acknowledges
// or dead-letters review.submitted deliveries.
type ReviewProcessor struct {
	repo       repository.ReviewWriter
	publisher  ReviewStoredPublisher
	maxBackoff time.Duration
	logger     *slog.Logger
	sleep      func(context.Context, time.Duration) bool
}

// NewReviewProcessor constructs a ReviewProcessor.
func NewReviewProcessor(
	repo repository.ReviewWriter,
	publisher ReviewStoredPublisher,
	maxBackoff time.Duration,
	logger *slog.Logger,
) *ReviewProcessor {
	return &ReviewProcessor{
		repo:       repo,
		publisher:  publisher,
		maxBackoff: maxBackoff,
		logger:     logger,
		sleep:      Sleep,
	}
}

// Process handles a single review.submitted delivery.
func (processor *ReviewProcessor) Process(ctx context.Context, delivery Delivery) {
	input, err := ParseAndValidateReview(delivery.Body())
	if err != nil {
		processor.logger.Warn("rejecting invalid review.submitted to DLQ", "err", err.Error())
		if nackErr := delivery.Nack(false, false); nackErr != nil {
			processor.logger.Error("failed to nack invalid review.submitted", "err", nackErr.Error())
		}
		return
	}

	exists, ok := processor.checkMovieExistsWithRetry(ctx, input.MovieID)
	if !ok {
		return
	}
	if !exists {
		processor.logger.Warn("rejecting review.submitted for unknown movie to DLQ", "movie_id", input.MovieID.Hex(), "user_id", input.UserID)
		if nackErr := delivery.Nack(false, false); nackErr != nil {
			processor.logger.Error("failed to nack missing movie review.submitted", "err", nackErr.Error())
		}
		return
	}

	shouldPublish, ok := processor.upsertWithRetry(ctx, input)
	if !ok {
		return
	}

	if shouldPublish && processor.publisher != nil {
		event := ReviewStoredEvent{
			MovieID: input.MovieID.Hex(),
			UserID:  input.UserID,
			Rating:  input.Rating,
			Date:    input.SubmittedAt,
		}
		if !processor.publishWithRetry(ctx, event) {
			return
		}
	}

	if ackErr := delivery.Ack(false); ackErr != nil {
		processor.logger.Error("failed to ack processed review.submitted", "err", ackErr.Error(), "movie_id", input.MovieID.Hex(), "user_id", input.UserID)
	}
}

func (processor *ReviewProcessor) checkMovieExistsWithRetry(ctx context.Context, movieID bson.ObjectID) (bool, bool) {
	backoff := NewBackoff(processor.maxBackoff)
	for {
		if ctx.Err() != nil {
			return false, false
		}
		exists, err := processor.repo.MovieExists(ctx, movieID)
		if err == nil {
			return exists, true
		}
		delay := backoff.Next()
		processor.logger.Warn("transient error checking movie existence, retrying", "err", err.Error(), "movie_id", movieID.Hex(), "retry_in_s", delay.Seconds())
		if !processor.sleep(ctx, delay) {
			return false, false
		}
	}
}

func (processor *ReviewProcessor) upsertWithRetry(ctx context.Context, input repository.ReviewUpsertInput) (bool, bool) {
	backoff := NewBackoff(processor.maxBackoff)
	for {
		if ctx.Err() != nil {
			return false, false
		}
		shouldPublish, err := processor.repo.UpsertReview(ctx, input)
		if err == nil {
			return shouldPublish, true
		}
		delay := backoff.Next()
		processor.logger.Warn("transient error upserting review, retrying", "err", err.Error(), "movie_id", input.MovieID.Hex(), "user_id", input.UserID, "retry_in_s", delay.Seconds())
		if !processor.sleep(ctx, delay) {
			return false, false
		}
	}
}

func (processor *ReviewProcessor) publishWithRetry(ctx context.Context, event ReviewStoredEvent) bool {
	backoff := NewBackoff(processor.maxBackoff)
	for {
		if ctx.Err() != nil {
			return false
		}
		err := processor.publisher.PublishReviewStored(ctx, event)
		if err == nil {
			return true
		}
		delay := backoff.Next()
		processor.logger.Warn("transient error publishing review.stored, retrying", "err", err.Error(), "movie_id", event.MovieID, "user_id", event.UserID, "retry_in_s", delay.Seconds())
		if !processor.sleep(ctx, delay) {
			return false
		}
	}
}
