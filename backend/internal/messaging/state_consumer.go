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

	amqp "github.com/rabbitmq/amqp091-go"

	"dcic-flix26/backend/internal/state"
)

const (
	systemStateStream = "system.state"
	streamPrefetch    = 10
)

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

type systemStateEnvelope struct {
	MessageID     string     `json:"message_id"`
	SchemaVersion *strictInt `json:"schema_version"`
	EmittedBy     string     `json:"emitted_by"`
	EmittedAt     string     `json:"emitted_at"`
	State         string     `json:"state"`
}

// HandleStateMessage validates a system.state payload and updates tracker.
func HandleStateMessage(body []byte, tracker *state.Tracker, logger *slog.Logger) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var envelope systemStateEnvelope
	if err := decoder.Decode(&envelope); err != nil {
		logger.Warn("ignoring malformed system.state message", "err", err.Error())
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		logger.Warn("ignoring system.state message with trailing JSON")
		return fmt.Errorf("unexpected trailing JSON data")
	}
	if envelope.SchemaVersion == nil || envelope.SchemaVersion.val != 1 {
		logger.Warn("ignoring unsupported system.state schema_version", "message_id", envelope.MessageID)
		return fmt.Errorf("unsupported schema_version")
	}
	parsed, ok := state.Parse(envelope.State)
	if !ok {
		logger.Warn("ignoring unknown system.state value", "state", envelope.State, "message_id", envelope.MessageID)
		return fmt.Errorf("unknown state %q", envelope.State)
	}

	if tracker.Apply(envelope.MessageID, parsed) {
		logger.Info("system state updated", "state", string(parsed), "message_id", envelope.MessageID, "emitted_by", envelope.EmittedBy)
	}
	return nil
}

// RunStateConsumer maintains a passive subscription to the RabbitMQ system.state
// stream from offset "first", reconnecting with bounded exponential backoff.
func RunStateConsumer(
	ctx context.Context,
	uri string,
	timeout time.Duration,
	maxBackoff time.Duration,
	tracker *state.Tracker,
	logger *slog.Logger,
) {
	backoff := NewBackoff(maxBackoff)
	for {
		if ctx.Err() != nil {
			return
		}

		err := consumeStateSession(ctx, uri, timeout, tracker, logger, backoff)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			delay := backoff.Next()
			logger.Warn("system.state consumer disconnected, reconnecting", "err", err.Error(), "retry_in_s", delay.Seconds())
			if !Sleep(ctx, delay) {
				return
			}
		}
	}
}

func consumeStateSession(
	ctx context.Context,
	uri string,
	timeout time.Duration,
	tracker *state.Tracker,
	logger *slog.Logger,
	backoff *Backoff,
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

	if err := channel.Qos(streamPrefetch, 0, false); err != nil {
		return fmt.Errorf("set qos: %w", err)
	}

	// Passive consumption only: topology is declared in rabbitmq/definitions.json.
	deliveries, err := channel.Consume(
		systemStateStream,
		"",
		false,
		false,
		false,
		false,
		amqp.Table{"x-stream-offset": "first"},
	)
	if err != nil {
		return fmt.Errorf("consume %s: %w", systemStateStream, err)
	}

	backoff.Reset()
	logger.Info("subscribed to system.state stream")

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case delivery, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("system.state delivery channel closed")
			}
			_ = HandleStateMessage(delivery.Body, tracker, logger)
			if err := delivery.Ack(false); err != nil {
				return fmt.Errorf("ack system.state delivery: %w", err)
			}
		}
	}
}
