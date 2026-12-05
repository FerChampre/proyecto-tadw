package repository

import (
	"context"
	"math"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"dcic-flix26/auditor/internal/domain"
)

// SummaryGroupID holds the composite grouping key for /v1/summary.
type SummaryGroupID struct {
	Category string `bson:"category"`
	Action   string `bson:"action"`
}

// SummaryGroupRow represents one aggregated (category, action) bucket.
type SummaryGroupRow struct {
	ID            SummaryGroupID `bson:"_id"`
	Count         int64          `bson:"count"`
	MaxOccurredAt time.Time      `bson:"max_occurred_at"`
}

// RecordsCountEntry holds the $count facet document.
type RecordsCountEntry struct {
	N int64 `bson:"n"`
}

// RecordsFacetResult holds the $facet aggregation output for GET /v1/records.
type RecordsFacetResult struct {
	Items []domain.AuditRecord `bson:"items"`
	Total []RecordsCountEntry  `bson:"total"`
}

// InsertRecord persists record idempotently using _id = record_id.
// Duplicate key errors (E11000) are treated as already processed.
func (repo *MongoRepository) InsertRecord(ctx context.Context, record domain.AuditRecord) error {
	opCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	_, err := repo.auditRecords.InsertOne(opCtx, record)
	if err != nil && mongo.IsDuplicateKeyError(err) {
		return nil
	}
	return err
}

// BuildSummaryPipeline builds the single $group + $sort pipeline for GET /v1/summary.
func BuildSummaryPipeline() mongo.Pipeline {
	return mongo.Pipeline{
		{{
			Key: "$group",
			Value: bson.D{
				{Key: "_id", Value: bson.D{
					{Key: "category", Value: "$category"},
					{Key: "action", Value: "$action"},
				}},
				{Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}},
				{Key: "max_occurred_at", Value: bson.D{{Key: "$max", Value: "$occurred_at"}}},
			},
		}},
		{{
			Key: "$sort",
			Value: bson.D{
				{Key: "_id.category", Value: 1},
				{Key: "_id.action", Value: 1},
			},
		}},
	}
}

// AssembleSummary computes total_records, by_category, and last_record_at from grouped rows.
func AssembleSummary(rows []SummaryGroupRow) domain.Summary {
	entries := make([]domain.SummaryEntry, 0, len(rows))
	var total int64
	var latest *time.Time

	for _, row := range rows {
		entries = append(entries, domain.SummaryEntry{
			Category: row.ID.Category,
			Action:   row.ID.Action,
			Count:    row.Count,
		})
		total += row.Count
		if !row.MaxOccurredAt.IsZero() {
			ts := row.MaxOccurredAt.UTC()
			if latest == nil || ts.After(*latest) {
				latest = &ts
			}
		}
	}

	return domain.Summary{
		TotalRecords: total,
		ByCategory:   entries,
		LastRecordAt: latest,
	}
}

// GetSummary returns consolidated macro metrics from a single MongoDB aggregation.
func (repo *MongoRepository) GetSummary(ctx context.Context) (domain.Summary, error) {
	opCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	cursor, err := repo.auditRecords.Aggregate(opCtx, BuildSummaryPipeline())
	if err != nil {
		return domain.Summary{}, err
	}
	defer cursor.Close(context.Background())

	var rows []SummaryGroupRow
	if err := cursor.All(opCtx, &rows); err != nil {
		return domain.Summary{}, err
	}
	return AssembleSummary(rows), nil
}

// BuildRecordsFilter builds the AND match document from non-empty filter fields.
func BuildRecordsFilter(filter domain.RecordFilter) bson.D {
	clauses := make(bson.D, 0, 5)
	if filter.Category != "" {
		clauses = append(clauses, bson.E{Key: "category", Value: filter.Category})
	}
	if filter.Collection != "" {
		clauses = append(clauses, bson.E{Key: "collection", Value: filter.Collection})
	}
	if filter.Action != "" {
		clauses = append(clauses, bson.E{Key: "action", Value: filter.Action})
	}
	if filter.Source != "" {
		clauses = append(clauses, bson.E{Key: "source", Value: filter.Source})
	}
	if filter.DocumentID != "" {
		clauses = append(clauses, bson.E{Key: "document_id", Value: filter.DocumentID})
	}
	return clauses
}

// BuildRecordsPipeline builds the single $match + $sort + $facet pipeline returning items and total together.
// Placing $sort before $facet allows MongoDB to satisfy ordering using the audit_records indexes.
func BuildRecordsPipeline(filter domain.RecordFilter) mongo.Pipeline {
	page, pageSize := normalizePagination(filter.Page, filter.PageSize)
	skip := computeSkip(page, pageSize)

	pipeline := mongo.Pipeline{}
	if match := BuildRecordsFilter(filter); len(match) > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$match", Value: match}})
	}

	pipeline = append(pipeline, bson.D{{
		Key: "$sort",
		Value: bson.D{
			{Key: "occurred_at", Value: -1},
			{Key: "_id", Value: 1},
		},
	}})

	facet := bson.D{
		{
			Key: "items",
			Value: bson.A{
				bson.D{{Key: "$skip", Value: skip}},
				bson.D{{Key: "$limit", Value: int64(pageSize)}},
			},
		},
		{
			Key: "total",
			Value: bson.A{
				bson.D{{Key: "$count", Value: "n"}},
			},
		},
	}
	pipeline = append(pipeline, bson.D{{Key: "$facet", Value: facet}})
	return pipeline
}

func computeSkip(page, pageSize int) int64 {
	if page <= 1 || pageSize <= 0 {
		return 0
	}
	p := int64(page - 1)
	ps := int64(pageSize)
	if p > math.MaxInt64/ps {
		return math.MaxInt64
	}
	return p * ps
}

// DecodeRecordsFacet normalizes decoded items and extracts total from a $facet result.
func DecodeRecordsFacet(raw RecordsFacetResult, page, pageSize int) domain.Page[domain.AuditRecord] {
	normPage, normPageSize := normalizePagination(page, pageSize)
	items := make([]domain.AuditRecord, len(raw.Items))
	for idx, rec := range raw.Items {
		rec.Before = domain.NormalizeBSONValue(rec.Before)
		rec.After = domain.NormalizeBSONValue(rec.After)
		rec.OccurredAt = rec.OccurredAt.UTC()
		items[idx] = rec
	}
	var total int64
	if len(raw.Total) > 0 {
		total = raw.Total[0].N
	}
	return domain.Page[domain.AuditRecord]{
		Items:    items,
		Page:     normPage,
		PageSize: normPageSize,
		Total:    total,
	}
}

// ListRecords executes the single $match + $facet aggregation for GET /v1/records.
func (repo *MongoRepository) ListRecords(ctx context.Context, filter domain.RecordFilter) (domain.Page[domain.AuditRecord], error) {
	opCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	page, pageSize := normalizePagination(filter.Page, filter.PageSize)
	cursor, err := repo.auditRecords.Aggregate(opCtx, BuildRecordsPipeline(filter))
	if err != nil {
		return domain.Page[domain.AuditRecord]{}, err
	}
	defer cursor.Close(context.Background())

	var results []RecordsFacetResult
	if err := cursor.All(opCtx, &results); err != nil {
		return domain.Page[domain.AuditRecord]{}, err
	}
	if len(results) == 0 {
		return domain.Page[domain.AuditRecord]{
			Items:    []domain.AuditRecord{},
			Page:     page,
			PageSize: pageSize,
			Total:    0,
		}, nil
	}
	return DecodeRecordsFacet(results[0], page, pageSize), nil
}

func normalizePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 24
	}
	return page, pageSize
}
