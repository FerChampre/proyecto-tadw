package repository

import (
	"context"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"dcic-flix26/auditor/internal/domain"
)

const auditRecordsCollection = "audit_records"

// AuditWriter persists audit records idempotently into audit_records.
type AuditWriter interface {
	InsertRecord(ctx context.Context, record domain.AuditRecord) error
}

// AuditReader queries macro summaries and paginated audit records.
type AuditReader interface {
	GetSummary(ctx context.Context) (domain.Summary, error)
	ListRecords(ctx context.Context, filter domain.RecordFilter) (domain.Page[domain.AuditRecord], error)
}

// MongoRepository implements AuditWriter and AuditReader backed exclusively by audit_records.
type MongoRepository struct {
	client       *mongo.Client
	auditRecords *mongo.Collection
	timeout      time.Duration
	logger       *slog.Logger
}

// NewMongoRepository creates a MongoDB repository with bounded server selection and op timeouts.
func NewMongoRepository(uri, databaseName string, timeout time.Duration, logger *slog.Logger) (*MongoRepository, error) {
	clientOptions := options.Client().
		ApplyURI(uri).
		SetConnectTimeout(timeout).
		SetServerSelectionTimeout(timeout)

	client, err := mongo.Connect(clientOptions)
	if err != nil {
		return nil, err
	}

	database := client.Database(databaseName)
	return &MongoRepository{
		client:       client,
		auditRecords: database.Collection(auditRecordsCollection),
		timeout:      timeout,
		logger:       logger,
	}, nil
}

// Close disconnects the underlying MongoDB client.
func (repo *MongoRepository) Close(ctx context.Context) error {
	return repo.client.Disconnect(ctx)
}

func (repo *MongoRepository) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if repo.timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, repo.timeout)
}
