package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	reviewsExchange        = "reviews"
	reviewStoredRoutingKey = "review.stored"
	serviceName            = "catalog-api"
)

type reviewStoredPayload struct {
	MessageID     string `json:"message_id"`
	SchemaVersion int    `json:"schema_version"`
	EmittedBy     string `json:"emitted_by"`
	EmittedAt     string `json:"emitted_at"`
	MovieID       string `json:"movie_id"`
	UserID        string `json:"user_id"`
	Rating        int    `json:"rating"`
	Date          string `json:"date"`
}

// BuildReviewStoredMessage serializes a review.stored event matching 04-mensajes.md §5.4.
func BuildReviewStoredMessage(event ReviewStoredEvent, now time.Time) ([]byte, error) {
	payload := reviewStoredPayload{
		MessageID:     uuid.NewString(),
		SchemaVersion: 1,
		EmittedBy:     serviceName,
		EmittedAt:     now.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano),
		MovieID:       event.MovieID,
		UserID:        event.UserID,
		Rating:        event.Rating,
		Date:          event.Date.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano),
	}
	return json.Marshal(payload)
}

// AMQPReviewStoredPublisher publishes persistent review.stored messages using publisher confirms.
type AMQPReviewStoredPublisher struct {
	uri     string
	timeout time.Duration

	mu         sync.Mutex
	connection *amqp.Connection
	channel    *amqp.Channel
}

// NewAMQPReviewStoredPublisher creates a confirm-mode RabbitMQ publisher for review.stored.
func NewAMQPReviewStoredPublisher(uri string, timeout time.Duration) *AMQPReviewStoredPublisher {
	return &AMQPReviewStoredPublisher{
		uri:     uri,
		timeout: timeout,
	}
}

// PublishReviewStored publishes event to the reviews exchange and waits for broker confirmation.
func (publisher *AMQPReviewStoredPublisher) PublishReviewStored(ctx context.Context, event ReviewStoredEvent) error {
	body, err := BuildReviewStoredMessage(event, time.Now())
	if err != nil {
		return fmt.Errorf("marshal review.stored: %w", err)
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
		reviewStoredRoutingKey,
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
		return fmt.Errorf("publish review.stored: %w", err)
	}
	if confirmation == nil {
		publisher.resetLocked()
		return fmt.Errorf("missing deferred confirmation from rabbitmq")
	}

	acked, err := confirmation.WaitContext(publishCtx)
	if err != nil || !acked {
		publisher.resetLocked()
		if err != nil {
			return fmt.Errorf("wait review.stored confirm: %w", err)
		}
		return fmt.Errorf("broker nacked review.stored")
	}

	return nil
}

// Close tears down any open AMQP connection held by the publisher.
func (publisher *AMQPReviewStoredPublisher) Close() {
	publisher.mu.Lock()
	defer publisher.mu.Unlock()
	publisher.resetLocked()
}

func (publisher *AMQPReviewStoredPublisher) ensureChannelLocked() error {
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

func (publisher *AMQPReviewStoredPublisher) resetLocked() {
	if publisher.channel != nil {
		_ = publisher.channel.Close()
		publisher.channel = nil
	}
	if publisher.connection != nil {
		_ = publisher.connection.Close()
		publisher.connection = nil
	}
}
