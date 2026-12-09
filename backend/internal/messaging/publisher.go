package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	reviewsExchange          = "reviews"
	reviewSubmittedRouting   = "review.submitted"
	backendServiceName       = "backend"
	reviewSubmittedSchemaVer = 1
)

// ReviewSubmittedEvent represents the payload fields for review.submitted (04-mensajes.md §5.2).
type ReviewSubmittedEvent struct {
	MessageID   string
	MovieID     string
	UserID      string
	UserName    string
	UserEmail   string
	Rating      int
	Comment     string
	SubmittedAt time.Time
}

// ReviewSubmittedPublisher publishes review.submitted events with broker confirmation.
type ReviewSubmittedPublisher interface {
	PublishReviewSubmitted(ctx context.Context, event ReviewSubmittedEvent) error
}

type reviewSubmittedPayload struct {
	MessageID     string `json:"message_id"`
	SchemaVersion int    `json:"schema_version"`
	EmittedBy     string `json:"emitted_by"`
	EmittedAt     string `json:"emitted_at"`
	MovieID       string `json:"movie_id"`
	UserID        string `json:"user_id"`
	UserName      string `json:"user_name"`
	UserEmail     string `json:"user_email"`
	Rating        int    `json:"rating"`
	Comment       string `json:"comment"`
	SubmittedAt   string `json:"submitted_at"`
}

// BuildReviewSubmittedMessage serializes a review.submitted message matching 04-mensajes.md §5.2.
func BuildReviewSubmittedMessage(event ReviewSubmittedEvent, emittedAt time.Time) ([]byte, error) {
	payload := reviewSubmittedPayload{
		MessageID:     event.MessageID,
		SchemaVersion: reviewSubmittedSchemaVer,
		EmittedBy:     backendServiceName,
		EmittedAt:     emittedAt.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano),
		MovieID:       event.MovieID,
		UserID:        event.UserID,
		UserName:      event.UserName,
		UserEmail:     event.UserEmail,
		Rating:        event.Rating,
		Comment:       event.Comment,
		SubmittedAt:   event.SubmittedAt.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano),
	}
	return json.Marshal(payload)
}

// AMQPReviewSubmittedPublisher publishes persistent review.submitted messages using publisher confirms.
type AMQPReviewSubmittedPublisher struct {
	uri     string
	timeout time.Duration

	mu         sync.Mutex
	connection *amqp.Connection
	channel    *amqp.Channel
}

// NewAMQPReviewSubmittedPublisher creates a confirm-mode RabbitMQ publisher for review.submitted.
func NewAMQPReviewSubmittedPublisher(uri string, timeout time.Duration) *AMQPReviewSubmittedPublisher {
	return &AMQPReviewSubmittedPublisher{
		uri:     uri,
		timeout: timeout,
	}
}

// PublishReviewSubmitted publishes event to the reviews exchange and waits for broker confirmation.
func (publisher *AMQPReviewSubmittedPublisher) PublishReviewSubmitted(ctx context.Context, event ReviewSubmittedEvent) error {
	body, err := BuildReviewSubmittedMessage(event, event.SubmittedAt)
	if err != nil {
		return fmt.Errorf("marshal review.submitted: %w", err)
	}

	publisher.mu.Lock()
	defer publisher.mu.Unlock()

	if err := publisher.ensureChannelLocked(); err != nil {
		return err
	}

	publishCtx, cancel := context.WithTimeout(ctx, publisher.timeout)
	defer cancel()

	confirmation, err := publisher.channel.PublishWithDeferredConfirmWithContext(
		publishCtx,
		reviewsExchange,
		reviewSubmittedRouting,
		false,
		false,
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Body:         body,
		},
	)
	if err != nil {
		publisher.resetLocked()
		return fmt.Errorf("publish review.submitted: %w", err)
	}
	if confirmation == nil {
		publisher.resetLocked()
		return fmt.Errorf("missing deferred confirmation from rabbitmq")
	}

	acked, err := confirmation.WaitContext(publishCtx)
	if err != nil || !acked {
		publisher.resetLocked()
		if err != nil {
			return fmt.Errorf("wait review.submitted confirm: %w", err)
		}
		return fmt.Errorf("broker nacked review.submitted")
	}

	return nil
}

// Close tears down any open AMQP connection held by the publisher.
func (publisher *AMQPReviewSubmittedPublisher) Close() {
	publisher.mu.Lock()
	defer publisher.mu.Unlock()
	publisher.resetLocked()
}

func (publisher *AMQPReviewSubmittedPublisher) ensureChannelLocked() error {
	if publisher.connection != nil && !publisher.connection.IsClosed() && publisher.channel != nil && !publisher.channel.IsClosed() {
		return nil
	}
	publisher.resetLocked()

	connection, err := amqp.DialConfig(publisher.uri, amqp.Config{
		Dial: amqp.DefaultDial(publisher.timeout),
	})
	if err != nil {
		return fmt.Errorf("dial rabbitmq for publish: %w", err)
	}
	channel, err := connection.Channel()
	if err != nil {
		_ = connection.Close()
		return fmt.Errorf("open publish channel: %w", err)
	}
	if err := channel.Confirm(false); err != nil {
		_ = channel.Close()
		_ = connection.Close()
		return fmt.Errorf("enable publisher confirms: %w", err)
	}

	publisher.connection = connection
	publisher.channel = channel
	return nil
}

func (publisher *AMQPReviewSubmittedPublisher) resetLocked() {
	if publisher.channel != nil {
		_ = publisher.channel.Close()
		publisher.channel = nil
	}
	if publisher.connection != nil {
		_ = publisher.connection.Close()
		publisher.connection = nil
	}
}
