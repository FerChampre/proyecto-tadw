package messaging

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	// CurationChangesQueue is the predeclared quorum queue consumed by auditor.
	CurationChangesQueue = "auditor.curation-changes"
	// ConsumerPrefetch configures manual-ack QoS prefetch count.
	ConsumerPrefetch = 20
)

type sessionRunner func(ctx context.Context, onConnected func()) error

// RunConsumer passively consumes auditor.curation-changes without declaring topology,
// reconnecting inside the process with bounded exponential backoff on failures.
func RunConsumer(
	ctx context.Context,
	uri string,
	timeout time.Duration,
	maxBackoff time.Duration,
	processor DeliveryProcessor,
	logger *slog.Logger,
) {
	runConsumerLoop(
		ctx,
		maxBackoff,
		func(sessionCtx context.Context, onConnected func()) error {
			return consumeAMQPSession(sessionCtx, uri, timeout, processor, logger, onConnected)
		},
		Sleep,
		logger,
	)
}

func runConsumerLoop(
	ctx context.Context,
	maxBackoff time.Duration,
	runSession sessionRunner,
	sleepFn func(context.Context, time.Duration) bool,
	logger *slog.Logger,
) {
	backoff := NewBackoff(maxBackoff)
	for {
		if ctx.Err() != nil {
			return
		}

		err := runSession(ctx, backoff.Reset)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			delay := backoff.Next()
			if logger != nil {
				logger.Warn("curation-changes consumer disconnected, reconnecting",
					"err", err.Error(),
					"retry_in_s", delay.Seconds(),
				)
			}
			if !sleepFn(ctx, delay) {
				return
			}
		}
	}
}

func consumeAMQPSession(
	ctx context.Context,
	uri string,
	timeout time.Duration,
	processor DeliveryProcessor,
	logger *slog.Logger,
	onConnected func(),
) error {
	connection, err := amqp.DialConfig(uri, amqp.Config{
		Dial: amqp.DefaultDial(timeout),
	})
	if err != nil {
		return fmt.Errorf("dial rabbitmq: %w", err)
	}
	defer connection.Close()

	channel, err := connection.Channel()
	if err != nil {
		return fmt.Errorf("open channel: %w", err)
	}
	defer channel.Close()

	if err := channel.Qos(ConsumerPrefetch, 0, false); err != nil {
		return fmt.Errorf("set qos: %w", err)
	}

	deliveries, err := channel.Consume(
		CurationChangesQueue,
		"",
		false, // manual ack
		false, // non-exclusive
		false,
		false,
		nil,
	)
	if err != nil {
		return fmt.Errorf("consume %s: %w", CurationChangesQueue, err)
	}

	if onConnected != nil {
		onConnected()
	}
	if logger != nil {
		logger.Info("curation-changes consumer started", "queue", CurationChangesQueue, "prefetch", ConsumerPrefetch)
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case delivery, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("curation-changes delivery channel closed")
			}
			processor.Process(ctx, amqpDelivery{raw: delivery})
		}
	}
}
