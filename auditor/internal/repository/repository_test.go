package repository

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"dcic-flix26/auditor/internal/domain"
)

func TestAuditIndexModels(t *testing.T) {
	models := AuditIndexModels()
	if len(models) != 5 {
		t.Fatalf("expected 5 indexes, got %d", len(models))
	}

	expected := []bson.D{
		{{Key: "occurred_at", Value: -1}, {Key: "_id", Value: 1}},
		{{Key: "document_id", Value: 1}, {Key: "occurred_at", Value: -1}, {Key: "_id", Value: 1}},
		{{Key: "source", Value: 1}, {Key: "occurred_at", Value: -1}, {Key: "_id", Value: 1}},
		{{Key: "collection", Value: 1}, {Key: "occurred_at", Value: -1}, {Key: "_id", Value: 1}},
		{{Key: "category", Value: 1}, {Key: "action", Value: 1}, {Key: "occurred_at", Value: -1}, {Key: "_id", Value: 1}},
	}
	for idx, want := range expected {
		got, ok := models[idx].Keys.(bson.D)
		if !ok {
			t.Fatalf("index %d keys not bson.D: %T", idx, models[idx].Keys)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("index %d mismatch: got %v, want %v", idx, got, want)
		}
	}
}

func TestRunIndexInitLoopBackoffAndCancellation(t *testing.T) {
	attempts := 0
	var delays []time.Duration
	ctx := context.Background()

	runIndexInitLoop(
		ctx,
		4*time.Second,
		func(context.Context) error {
			attempts++
			if attempts <= 4 {
				return errors.New("mongo unavailable")
			}
			return nil
		},
		func(_ context.Context, d time.Duration) bool {
			delays = append(delays, d)
			return true
		},
		nil,
	)

	if attempts != 5 {
		t.Fatalf("expected 5 attempts, got %d", attempts)
	}
	wantDelays := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second}
	if !reflect.DeepEqual(delays, wantDelays) {
		t.Fatalf("unexpected backoff delays: got %v, want %v", delays, wantDelays)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancelAttempts := 0
	runIndexInitLoop(
		cancelCtx,
		10*time.Second,
		func(context.Context) error {
			cancelAttempts++
			cancel()
			return errors.New("mongo down")
		},
		func(c context.Context, _ time.Duration) bool {
			return c.Err() == nil
		},
		nil,
	)
	if cancelAttempts != 1 {
		t.Fatalf("expected loop to stop immediately after cancellation, got %d attempts", cancelAttempts)
	}
}

func TestBuildSummaryPipelineAndAssembleSummary(t *testing.T) {
	pipeline := BuildSummaryPipeline()
	if len(pipeline) != 2 {
		t.Fatalf("expected 2 stages in summary pipeline, got %d", len(pipeline))
	}
	if pipeline[0][0].Key != "$group" || pipeline[1][0].Key != "$sort" {
		t.Fatalf("unexpected summary pipeline stages: %+v", pipeline)
	}

	empty := AssembleSummary(nil)
	if empty.TotalRecords != 0 || len(empty.ByCategory) != 0 || empty.LastRecordAt != nil {
		t.Fatalf("unexpected empty summary: %+v", empty)
	}

	t1 := time.Date(2026, 12, 4, 14, 3, 22, 120000000, time.UTC)
	t2 := time.Date(2026, 12, 4, 14, 3, 22, 450000000, time.UTC)
	summary := AssembleSummary([]SummaryGroupRow{
		{ID: SummaryGroupID{Category: "invalid_year", Action: "normalized"}, Count: 3, MaxOccurredAt: t1},
		{ID: SummaryGroupID{Category: "missing_rating", Action: "deleted"}, Count: 1, MaxOccurredAt: t1},
		{ID: SummaryGroupID{Category: "missing_rating", Action: "imputed"}, Count: 2, MaxOccurredAt: t2},
	})
	if summary.TotalRecords != 6 || len(summary.ByCategory) != 3 {
		t.Fatalf("unexpected summary totals: %+v", summary)
	}
	if summary.LastRecordAt == nil || !summary.LastRecordAt.Equal(t2) {
		t.Fatalf("expected last_record_at %v, got %v", t2, summary.LastRecordAt)
	}
}

func TestBuildRecordsPipelineAndDecodeFacet(t *testing.T) {
	emptyFilter := BuildRecordsFilter(domain.RecordFilter{})
	if len(emptyFilter) != 0 {
		t.Fatalf("expected empty filter, got %v", emptyFilter)
	}
	emptyPipeline := BuildRecordsPipeline(domain.RecordFilter{Page: 1, PageSize: 24})
	if len(emptyPipeline) != 2 || emptyPipeline[0][0].Key != "$sort" || emptyPipeline[1][0].Key != "$facet" {
		t.Fatalf("expected $sort + $facet pipeline when unfiltered, got %+v", emptyPipeline)
	}

	filteredPipeline := BuildRecordsPipeline(domain.RecordFilter{
		Category: "missing_rating",
		Source:   "llm",
		Page:     2,
		PageSize: 10,
	})
	if len(filteredPipeline) != 3 ||
		filteredPipeline[0][0].Key != "$match" ||
		filteredPipeline[1][0].Key != "$sort" ||
		filteredPipeline[2][0].Key != "$facet" {
		t.Fatalf("expected $match + $sort + $facet pipeline, got %+v", filteredPipeline)
	}

	overflowPipeline := BuildRecordsPipeline(domain.RecordFilter{
		Page:     math.MaxInt,
		PageSize: 100,
	})
	facetDoc := overflowPipeline[1][0].Value.(bson.D)
	itemsStages := facetDoc[0].Value.(bson.A)
	skipStage := itemsStages[0].(bson.D)
	if skipVal, ok := skipStage[0].Value.(int64); !ok || skipVal != math.MaxInt64 {
		t.Fatalf("expected saturated skip math.MaxInt64, got %T(%v)", skipStage[0].Value, skipStage[0].Value)
	}

	emptyPage := DecodeRecordsFacet(RecordsFacetResult{}, 1, 24)
	if emptyPage.Total != 0 || emptyPage.Items == nil || len(emptyPage.Items) != 0 {
		t.Fatalf("unexpected empty decoded page: %+v", emptyPage)
	}

	oid, _ := bson.ObjectIDFromHex("573a13a4f29313caabd10527")
	ts := time.Date(2026, 12, 4, 14, 3, 22, 300000000, time.UTC)
	decoded := DecodeRecordsFacet(RecordsFacetResult{
		Items: []domain.AuditRecord{{
			RecordID:   "11111111-2222-5333-8444-555555555555",
			Category:   "orphan_review",
			Action:     "deleted",
			Collection: "reviews",
			DocumentID: "573a13a4f29313caabd10527",
			Before: bson.D{
				{Key: "id", Value: oid},
				{Key: "user_email", Value: "usr_0042@example.com"},
			},
			Source:     "rule",
			OccurredAt: ts,
		}},
		Total: []RecordsCountEntry{{N: 42}},
	}, 2, 10)

	if decoded.Total != 42 || decoded.Page != 2 || decoded.PageSize != 10 || len(decoded.Items) != 1 {
		t.Fatalf("unexpected decoded page metadata: %+v", decoded)
	}
	beforeMap, ok := decoded.Items[0].Before.(map[string]any)
	if !ok || beforeMap["user_email"] != "usr_0042@example.com" || beforeMap["id"] != "573a13a4f29313caabd10527" {
		t.Fatalf("expected normalized before map with user_email, got %#v", decoded.Items[0].Before)
	}
}

func TestBSONRoundTripPreservesInt64AndFloat64Types(t *testing.T) {
	field := "imdb.rating"
	rec := domain.AuditRecord{
		RecordID:   "11111111-2222-5333-8444-555555555555",
		Category:   "invalid_imdb_rating",
		Action:     "normalized",
		Collection: "movies",
		DocumentID: "573a13a4f29313caabd10527",
		Field:      &field,
		Before:     int64(7),
		After:      float64(7.0),
		Source:     "rule",
		OccurredAt: time.Date(2026, 12, 4, 14, 3, 22, 120000000, time.UTC),
	}

	rawBSON, err := bson.Marshal(rec)
	if err != nil {
		t.Fatalf("bson.Marshal failed: %v", err)
	}
	var doc bson.Raw = rawBSON
	if doc.Lookup("_id").StringValue() != rec.RecordID {
		t.Fatalf("expected _id = record_id, got %v", doc.Lookup("_id"))
	}
	if doc.Lookup("before").Type != bson.TypeInt64 || doc.Lookup("before").Int64() != 7 {
		t.Fatalf("expected before bson.TypeInt64(7), got %v", doc.Lookup("before").Type)
	}
	if doc.Lookup("after").Type != bson.TypeDouble || doc.Lookup("after").Double() != 7.0 {
		t.Fatalf("expected after bson.TypeDouble(7.0), got %v", doc.Lookup("after").Type)
	}
	if doc.Lookup("occurred_at").Type != bson.TypeDateTime {
		t.Fatalf("expected occurred_at bson.TypeDateTime, got %v", doc.Lookup("occurred_at").Type)
	}

	dupErr := mongo.WriteException{
		WriteErrors: []mongo.WriteError{{Code: 11000, Message: "E11000 duplicate key error"}},
	}
	if !mongo.IsDuplicateKeyError(dupErr) {
		t.Fatalf("expected mongo.IsDuplicateKeyError to detect E11000")
	}

	var out domain.AuditRecord
	if err := bson.Unmarshal(rawBSON, &out); err != nil {
		t.Fatalf("bson.Unmarshal failed: %v", err)
	}
	jsonBytes, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if len(jsonBytes) == 0 {
		t.Fatalf("expected non-empty JSON")
	}
}
