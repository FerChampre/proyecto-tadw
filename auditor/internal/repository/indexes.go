package repository

import (
	"context"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const initialIndexBackoff = time.Second

// AuditIndexModels returns the 5 query and sorting indexes for audit_records.
func AuditIndexModels() []mongo.IndexModel {
	return []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "occurred_at", Value: -1},
				{Key: "_id", Value: 1},
			},
		},
		{
			Keys: bson.D{
				{Key: "document_id", Value: 1},
				{Key: "occurred_at", Value: -1},
				{Key: "_id", Value: 1},
			},
		},
		{
			Keys: bson.D{
				{Key: "source", Value: 1},
				{Key: "occurred_at", Value: -1},
				{Key: "_id", Value: 1},
			},
		},
		{
			Keys: bson.D{
				{Key: "collection", Value: 1},
				{Key: "occurred_at", Value: -1},
				{Key: "_id", Value: 1},
			},
		},
		{
			// Filter used by /audit when a summary row is selected.
			Keys: bson.D{
				{Key: "category", Value: 1},
				{Key: "action", Value: 1},
				{Key: "occurred_at", Value: -1},
				{Key: "_id", Value: 1},
			},
		},
	}
}

// EnsureIndexes idempotently creates the audit_records indexes within MONGO_TIMEOUT_S.
func (repo *MongoRepository) EnsureIndexes(ctx context.Context) error {
	opCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	_, err := repo.auditRecords.Indexes().CreateMany(opCtx, AuditIndexModels())
	return err
}

// RunIndexInitializer retries index creation in the background with bounded exponential backoff
// without blocking HTTP startup or /health.
func (repo *MongoRepository) RunIndexInitializer(ctx context.Context, maxBackoff time.Duration, logger *slog.Logger) {
	runIndexInitLoop(ctx, maxBackoff, repo.EnsureIndexes, sleepWithContext, logger)
}

func runIndexInitLoop(
	ctx context.Context,
	maxBackoff time.Duration,
	ensureFn func(context.Context) error,
	sleepFn func(context.Context, time.Duration) bool,
	logger *slog.Logger,
) {
	if maxBackoff < initialIndexBackoff {
		maxBackoff = initialIndexBackoff
	}
	delay := initialIndexBackoff

	for {
		if ctx.Err() != nil {
			return
		}
		err := ensureFn(ctx)
		if err == nil {
			if logger != nil {
				logger.Info("audit_records indexes ensured")
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		if logger != nil {
			logger.Warn("failed to ensure audit_records indexes, retrying", "err", err.Error(), "retry_in_s", delay.Seconds())
		}
		if !sleepFn(ctx, delay) {
			return
		}
		next := delay * 2
		if next > maxBackoff {
			next = maxBackoff
		}
		delay = next
	}
}

func sleepWithContext(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
