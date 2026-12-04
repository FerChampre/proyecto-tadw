package messaging

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"dcic-flix26/catalog-api/internal/state"
)

const (
	reviewIngestQueue = "catalog-api.review-ingest"
	ingestPrefetch    = 10
)

// RunReviewConsumer starts consuming catalog-api.review-ingest whenever state allows
// post-curation ingestion (curation_finished or indexed), and stops immediately if
// state regresses to curation_started.
func RunReviewConsumer(
	ctx context.Context,
	uri string,
	timeout time.Duration,
	maxBackoff time.Duration,
	tracker *state.Tracker,
	processor *ReviewProcessor,
	logger *slog.Logger,
) {
	backoff := NewBackoff(maxBackoff)
	for {
		if ctx.Err() != nil {
			return
		}

		if !tracker.CanConsumeReviews() {
			select {
			case <-ctx.Done():
				return
			case <-tracker.Notify():
				continue
			}
		}

		pausedByState, err := consumeReviewSession(ctx, uri, timeout, tracker, processor, logger, backoff)
		if ctx.Err() != nil {
			return
		}
		if pausedByState {
			logger.Info("pausing review-ingest consumer due to state change", "state", string(tracker.Current()))
			continue
		}
		if err != nil {
			delay := backoff.Next()
			logger.Warn("review-ingest consumer disconnected, reconnecting", "err", err.Error(), "retry_in_s", delay.Seconds())
			if !Sleep(ctx, delay) {
				return
			}
		}
	}
}

func consumeReviewSession(
	ctx context.Context,
	uri string,
	timeout time.Duration,
	tracker *state.Tracker,
	processor *ReviewProcessor,
	logger *slog.Logger,
	backoff *Backoff,
) (pausedByState bool, err error) {
	connection, err := amqp.DialConfig(uri, amqp.Config{
		Dial: amqp.DefaultDial(timeout),
	})
	if err != nil {
		return false, fmt.Errorf("dial rabbitmq: %w", err)
	}
	defer connection.Close()

	channel, err := connection.Channel()
	if err != nil {
		return false, fmt.Errorf("open channel: %w", err)
	}
	defer channel.Close()

	if err := channel.Qos(ingestPrefetch, 0, false); err != nil {
		return false, fmt.Errorf("set qos: %w", err)
	}

	deliveries, err := channel.Consume(
		reviewIngestQueue,
		"",
		false,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return false, fmt.Errorf("consume %s: %w", reviewIngestQueue, err)
	}

	backoff.Reset()
	logger.Info("review-ingest consumer started", "queue", reviewIngestQueue, "state", string(tracker.Current()))

	for {
		if !tracker.CanConsumeReviews() {
			return true, nil
		}

		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-tracker.Notify():
			if !tracker.CanConsumeReviews() {
				return true, nil
			}
		case delivery, ok := <-deliveries:
			if !ok {
				return false, fmt.Errorf("review-ingest delivery channel closed")
			}

			messageCtx, cancelMessage := context.WithCancel(ctx)
			done := make(chan struct{})
			go func(currentDelivery amqp.Delivery) {
				processor.Process(messageCtx, amqpDelivery{raw: currentDelivery})
				close(done)
			}(delivery)

		waitDelivery:
			for {
				select {
				case <-done:
					cancelMessage()
					break waitDelivery
				case <-ctx.Done():
					cancelMessage()
					<-done
					return false, ctx.Err()
				case <-tracker.Notify():
					if !tracker.CanConsumeReviews() {
						cancelMessage()
						<-done
						return true, nil
					}
				}
			}
		}
	}
}
