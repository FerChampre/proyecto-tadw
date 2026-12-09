package messaging

import (
	"context"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"dcic-flix26/auditor/internal/domain"
	"dcic-flix26/auditor/internal/repository"
)

// Delivery abstracts AMQP message acknowledgment for unit testing.
type Delivery interface {
	Body() []byte
	Ack(multiple bool) error
	Nack(multiple, requeue bool) error
}

// DeliveryProcessor handles a single message delivery.
type DeliveryProcessor interface {
	Process(ctx context.Context, delivery Delivery)
}

type amqpDelivery struct {
	raw amqp.Delivery
}

func (delivery amqpDelivery) Body() []byte                     { return delivery.raw.Body }
func (delivery amqpDelivery) Ack(multiple bool) error          { return delivery.raw.Ack(multiple) }
func (delivery amqpDelivery) Nack(multiple, requeue bool) error { return delivery.raw.Nack(multiple, requeue) }

// ChangeProcessor validates curation.change_applied deliveries, inserts them
// idempotently into MongoDB with bounded backoff, and acks or dead-letters them.
type ChangeProcessor struct {
	writer     repository.AuditWriter
	maxBackoff time.Duration
	logger     *slog.Logger
	sleep      func(context.Context, time.Duration) bool
}

// NewChangeProcessor constructs a ChangeProcessor.
func NewChangeProcessor(
	writer repository.AuditWriter,
	maxBackoff time.Duration,
	logger *slog.Logger,
) *ChangeProcessor {
	return &ChangeProcessor{
		writer:     writer,
		maxBackoff: maxBackoff,
		logger:     logger,
		sleep:      Sleep,
	}
}

// Process validates and persists a single curation.change_applied delivery.
func (processor *ChangeProcessor) Process(ctx context.Context, delivery Delivery) {
	record, err := domain.ParseCurationChangeEvent(delivery.Body())
	if err != nil {
		if processor.logger != nil {
			processor.logger.Warn("rejecting invalid curation.change_applied to DLQ", "err", err.Error())
		}
		if nackErr := delivery.Nack(false, false); nackErr != nil && processor.logger != nil {
			processor.logger.Error("failed to nack invalid curation.change_applied", "err", nackErr.Error())
		}
		return
	}

	if !processor.insertWithRetry(ctx, record) {
		return
	}

	if ackErr := delivery.Ack(false); ackErr != nil && processor.logger != nil {
		processor.logger.Error("failed to ack curation.change_applied", "err", ackErr.Error(), "record_id", record.RecordID)
	}
}

func (processor *ChangeProcessor) insertWithRetry(ctx context.Context, record domain.AuditRecord) bool {
	backoff := NewBackoff(processor.maxBackoff)
	for {
		if ctx.Err() != nil {
			return false
		}
		err := processor.writer.InsertRecord(ctx, record)
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		delay := backoff.Next()
		if processor.logger != nil {
			processor.logger.Warn("transient error inserting audit record, retrying",
				"err", err.Error(),
				"record_id", record.RecordID,
				"retry_in_s", delay.Seconds(),
			)
		}
		if !processor.sleep(ctx, delay) {
			return false
		}
	}
}
