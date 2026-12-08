package domain

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const validRecordUUID = "11111111-2222-5333-8444-555555555555"
const validDocID = "573a13a4f29313caabd10527"

func TestParseValidLLMImputationWithMillis(t *testing.T) {
	payload := []byte(`{
		"message_id": "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		"schema_version": 1,
		"emitted_by": "sanitizer",
		"emitted_at": "2026-12-04T14:03:22.120Z",
		"record": {
			"record_id": "` + validRecordUUID + `",
			"category": "missing_rating",
			"action": "imputed",
			"collection": "reviews",
			"document_id": "` + validDocID + `",
			"field": "rating",
			"before": null,
			"after": 5,
			"source": "llm",
			"justification": "Elogia el guion y las actuaciones.",
			"llm_input": "A <great> \"film\" & cast.",
			"occurred_at": "2026-12-04T14:03:22.120Z"
		}
	}`)

	rec, err := ParseCurationChangeEvent(payload)
	if err != nil {
		t.Fatalf("expected valid payload, got error: %v", err)
	}
	if rec.RecordID != validRecordUUID || rec.Category != "missing_rating" || rec.Action != "imputed" {
		t.Fatalf("unexpected record metadata: %+v", rec)
	}
	if rec.Field == nil || *rec.Field != "rating" {
		t.Fatalf("expected field=rating, got %v", rec.Field)
	}
	if rec.Before != nil {
		t.Fatalf("expected before=nil, got %v", rec.Before)
	}
	afterInt, ok := rec.After.(int64)
	if !ok || afterInt != 5 {
		t.Fatalf("expected after=int64(5), got %T(%v)", rec.After, rec.After)
	}
	if rec.Justification == nil || *rec.Justification != "Elogia el guion y las actuaciones." {
		t.Fatalf("unexpected justification: %v", rec.Justification)
	}
	if rec.LLMInput == nil || *rec.LLMInput != `A <great> "film" & cast.` {
		t.Fatalf("unexpected llm_input: %v", rec.LLMInput)
	}
	// Exposed as received, without HTML escaping (it is a review text).
	rawJSON, err := rec.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	if !bytes.Contains(rawJSON, []byte(`"llm_input":"A <great> \"film\" & cast."`)) {
		t.Fatalf("unexpected serialized llm_input: %s", rawJSON)
	}
	if FormatUTCMillis(rec.OccurredAt) != "2026-12-04T14:03:22.120Z" {
		t.Fatalf("unexpected formatted occurred_at: %s", FormatUTCMillis(rec.OccurredAt))
	}
}

func TestParseDeletedReviewPreservesUserEmailAndMissingTitleCategory(t *testing.T) {
	reviewPayload := []byte(`{
		"message_id": "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		"schema_version": 1,
		"emitted_by": "custom-emitter",
		"emitted_at": "2026-12-04T14:03:22Z",
		"record": {
			"record_id": "` + validRecordUUID + `",
			"category": "orphan_review",
			"action": "deleted",
			"collection": "reviews",
			"document_id": "` + validDocID + `",
			"field": null,
			"before": {
				"id": "` + validDocID + `",
				"user_id": "usr_0042",
				"user_email": "usr_0042@example.com",
				"rating": 4
			},
			"after": null,
			"source": "rule",
			"justification": null,
			"occurred_at": "2026-12-04T14:03:22Z"
		}
	}`)

	rec, err := ParseCurationChangeEvent(reviewPayload)
	if err != nil {
		t.Fatalf("expected valid orphan_review payload, got %v", err)
	}
	beforeMap, ok := rec.Before.(map[string]any)
	if !ok || beforeMap["user_email"] != "usr_0042@example.com" {
		t.Fatalf("expected user_email preserved in before, got %#v", rec.Before)
	}

	missingTitlePayload := []byte(`{
		"schema_version": 1,
		"record": {
			"record_id": "` + validRecordUUID + `",
			"category": "missing_title",
			"action": "deleted",
			"collection": "movies",
			"document_id": "` + validDocID + `",
			"field": null,
			"before": {"id": "` + validDocID + `", "title": "   "},
			"after": null,
			"source": "rule",
			"justification": null,
			"occurred_at": "2026-12-04T14:03:22.000Z"
		}
	}`)

	recTitle, err := ParseCurationChangeEvent(missingTitlePayload)
	if err != nil {
		t.Fatalf("expected valid missing_title payload, got %v", err)
	}
	if recTitle.Category != "missing_title" {
		t.Fatalf("expected category missing_title, got %s", recTitle.Category)
	}
}

func TestParsePreservesInt64VsFloat64Types(t *testing.T) {
	payload := []byte(`{
		"schema_version": 1,
		"record": {
			"record_id": "` + validRecordUUID + `",
			"category": "invalid_imdb_rating",
			"action": "normalized",
			"collection": "movies",
			"document_id": "` + validDocID + `",
			"field": "imdb.rating",
			"before": 7,
			"after": 7.0,
			"source": "rule",
			"justification": null,
			"occurred_at": "2026-12-04T14:03:22Z"
		}
	}`)

	rec, err := ParseCurationChangeEvent(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	bInt, ok := rec.Before.(int64)
	if !ok || bInt != 7 {
		t.Fatalf("expected before to be int64(7), got %T(%v)", rec.Before, rec.Before)
	}
	aFloat, ok := rec.After.(float64)
	if !ok || aFloat != 7.0 {
		t.Fatalf("expected after to be float64(7.0), got %T(%v)", rec.After, rec.After)
	}

	nestedPayload := []byte(`{
		"schema_version": 1,
		"record": {
			"record_id": "` + validRecordUUID + `",
			"category": "duplicate_movie",
			"action": "merged",
			"collection": "movies",
			"document_id": "` + validDocID + `",
			"field": null,
			"before": {"imdb": {"votes": 100, "rating": 7.0}, "arr": [1, 2.5]},
			"after": "` + validDocID + `",
			"source": "rule",
			"justification": null,
			"occurred_at": "2026-12-04T14:03:22Z"
		}
	}`)
	nestedRec, err := ParseCurationChangeEvent(nestedPayload)
	if err != nil {
		t.Fatalf("unexpected error on nested payload: %v", err)
	}
	bm := nestedRec.Before.(map[string]any)
	imdb := bm["imdb"].(map[string]any)
	if _, ok := imdb["votes"].(int64); !ok {
		t.Fatalf("expected nested votes as int64, got %T", imdb["votes"])
	}
	if _, ok := imdb["rating"].(float64); !ok {
		t.Fatalf("expected nested rating as float64, got %T", imdb["rating"])
	}
	arr := bm["arr"].([]any)
	if _, ok := arr[0].(int64); !ok {
		t.Fatalf("expected arr[0] as int64, got %T", arr[0])
	}
	if _, ok := arr[1].(float64); !ok {
		t.Fatalf("expected arr[1] as float64, got %T", arr[1])
	}
}

func TestParseMissingOptionalKeysBecomeNil(t *testing.T) {
	payload := []byte(`{
		"schema_version": 1,
		"record": {
			"record_id": "` + validRecordUUID + `",
			"category": "invalid_year",
			"action": "normalized",
			"collection": "movies",
			"document_id": "` + validDocID + `",
			"source": "rule",
			"occurred_at": "2026-12-04T14:03:22Z"
		}
	}`)

	rec, err := ParseCurationChangeEvent(payload)
	if err != nil {
		t.Fatalf("expected missing optional keys to be accepted as nil, got %v", err)
	}
	if rec.Field != nil || rec.Before != nil || rec.After != nil || rec.Justification != nil || rec.LLMInput != nil {
		t.Fatalf("expected field/before/after/justification/llm_input to be nil, got %+v", rec)
	}
}

func TestParseTimezoneOffsetConvertedToUTCAndSerialized(t *testing.T) {
	payload := []byte(`{
		"schema_version": 1,
		"record": {
			"record_id": "` + validRecordUUID + `",
			"category": "invalid_year",
			"action": "normalized",
			"collection": "movies",
			"document_id": "` + validDocID + `",
			"field": "year",
			"before": "2010è",
			"after": 2010,
			"source": "rule",
			"justification": null,
			"occurred_at": "2026-12-04T11:03:22.120-03:00"
		}
	}`)

	rec, err := ParseCurationChangeEvent(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if FormatUTCMillis(rec.OccurredAt) != "2026-12-04T14:03:22.120Z" {
		t.Fatalf("expected UTC 14:03:22.120Z, got %s", FormatUTCMillis(rec.OccurredAt))
	}

	rawJSON, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded["occurred_at"] != "2026-12-04T14:03:22.120Z" {
		t.Fatalf("unexpected serialized occurred_at: %v", decoded["occurred_at"])
	}
	for _, key := range []string{"justification", "llm_input"} {
		if value, exists := decoded[key]; !exists || value != nil {
			t.Fatalf("expected explicit %s: null, got %#v", key, value)
		}
	}
}

func TestParseRejectsPermanentErrors(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"corrupt json", `{bad`},
		{"null root", `null`},
		{"trailing json", `{"schema_version":1,"record":{}}{}`},
		{"schema_version 2", `{"schema_version":2,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"schema_version true", `{"schema_version":true,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"schema_version 1.0", `{"schema_version":1.0,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"schema_version string", `{"schema_version":"1","record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"missing record", `{"schema_version":1}`},
		{"uppercase uuid", `{"schema_version":1,"record":{"record_id":"11111111-2222-5333-8444-55555555555A","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"braced uuid", `{"schema_version":1,"record":{"record_id":"{` + validRecordUUID + `}","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"urn uuid", `{"schema_version":1,"record":{"record_id":"urn:uuid:` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"unknown category", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"bad_cat","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"unknown action", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"updated","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"unknown collection", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"users","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"invalid document_id", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"573A13A4F29313CAABD10527","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"empty field string", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","field":"  ","source":"rule","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"unknown source", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"manual","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"llm missing justification", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"missing_rating","action":"imputed","collection":"reviews","document_id":"` + validDocID + `","field":"rating","source":"llm","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"llm null justification", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"missing_rating","action":"imputed","collection":"reviews","document_id":"` + validDocID + `","field":"rating","source":"llm","justification":null,"occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"llm_input not a string", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"missing_rating","action":"imputed","collection":"reviews","document_id":"` + validDocID + `","field":"rating","source":"llm","justification":"ok","llm_input":5,"occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"llm blank justification", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"missing_rating","action":"imputed","collection":"reviews","document_id":"` + validDocID + `","field":"rating","source":"llm","justification":"   ","occurred_at":"2026-12-04T14:03:22Z"}}`},
		{"occurred_at missing timezone", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"2026-12-04T14:03:22"}}`},
		{"occurred_at invalid", `{"schema_version":1,"record":{"record_id":"` + validRecordUUID + `","category":"invalid_year","action":"normalized","collection":"movies","document_id":"` + validDocID + `","source":"rule","occurred_at":"not-a-date"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseCurationChangeEvent([]byte(tc.body)); err == nil {
				t.Fatalf("expected rejection for %s, got nil", tc.name)
			}
		})
	}
}

func TestNormalizeBSONValueNestedD(t *testing.T) {
	oid, err := bson.ObjectIDFromHex(validDocID)
	if err != nil {
		t.Fatalf("ObjectIDFromHex failed: %v", err)
	}
	dt := bson.NewDateTimeFromTime(time.Date(2026, 12, 4, 14, 3, 22, 125000000, time.UTC))
	raw := bson.D{
		{Key: "id", Value: oid},
		{Key: "user_email", Value: "user@example.com"},
		{Key: "imdb", Value: bson.D{{Key: "rating", Value: 7.5}, {Key: "votes", Value: int64(120)}}},
		{Key: "tags", Value: bson.A{"Action", bson.D{{Key: "k", Value: "v"}}}},
		{Key: "empty", Value: bson.A{}},
		{Key: "date", Value: dt},
	}

	normalized := NormalizeBSONValue(raw)
	m, ok := normalized.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", normalized)
	}
	if m["id"] != validDocID || m["user_email"] != "user@example.com" || m["date"] != "2026-12-04T14:03:22.125Z" {
		t.Fatalf("unexpected normalized scalar fields: %#v", m)
	}
	if emptySlice, ok := m["empty"].([]any); !ok || len(emptySlice) != 0 {
		t.Fatalf("expected non-nil empty []any, got %#v", m["empty"])
	}

	rawJSON, err := json.Marshal(AuditRecord{
		RecordID:   validRecordUUID,
		Category:   "orphan_review",
		Action:     "deleted",
		Collection: "reviews",
		DocumentID: validDocID,
		Before:     raw,
		Source:     "rule",
		OccurredAt: time.Date(2026, 12, 4, 14, 3, 22, 125000000, time.UTC),
	})
	if err != nil {
		t.Fatalf("AuditRecord MarshalJSON failed: %v", err)
	}
	var roundTrip map[string]any
	if err := json.Unmarshal(rawJSON, &roundTrip); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	beforeObj, ok := roundTrip["before"].(map[string]any)
	if !ok {
		t.Fatalf("expected before JSON object, got %T", roundTrip["before"])
	}
	if !reflect.DeepEqual(beforeObj["empty"], []any{}) {
		t.Fatalf("expected empty JSON array, got %#v", beforeObj["empty"])
	}
}

func TestSummaryAndPageMarshalJSONDefaults(t *testing.T) {
	summary := Summary{}
	sumBytes, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("Marshal summary failed: %v", err)
	}
	var sumMap map[string]any
	_ = json.Unmarshal(sumBytes, &sumMap)
	if !reflect.DeepEqual(sumMap["by_category"], []any{}) {
		t.Fatalf("expected empty array for by_category, got %#v", sumMap["by_category"])
	}
	if val, exists := sumMap["last_record_at"]; !exists || val != nil {
		t.Fatalf("expected explicit null last_record_at, got %#v", sumMap)
	}

	page := Page[AuditRecord]{Page: 1, PageSize: 24, Total: 0}
	pageBytes, err := json.Marshal(page)
	if err != nil {
		t.Fatalf("Marshal page failed: %v", err)
	}
	var pageMap map[string]any
	_ = json.Unmarshal(pageBytes, &pageMap)
	if !reflect.DeepEqual(pageMap["items"], []any{}) {
		t.Fatalf("expected empty array for page items, got %#v", pageMap["items"])
	}
}

func TestMarshalJSONPreservesHTMLCharsUnescaped(t *testing.T) {
	field := "title"
	rec := AuditRecord{
		RecordID:   validRecordUUID,
		Category:   "title_whitespace",
		Action:     "normalized",
		Collection: "movies",
		DocumentID: validDocID,
		Field:      &field,
		Before:     "  Pride & Prejudice <3  ",
		After:      "Pride & Prejudice <3",
		Source:     "rule",
		OccurredAt: time.Date(2026, 12, 4, 14, 3, 22, 0, time.UTC),
	}

	raw, err := rec.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, `\u0026`) || strings.Contains(text, `\u003c`) {
		t.Fatalf("expected HTML characters unescaped in MarshalJSON, got %s", text)
	}
	if !strings.Contains(text, `"Pride & Prejudice <3"`) {
		t.Fatalf("expected literal unescaped string in MarshalJSON, got %s", text)
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rec); err != nil {
		t.Fatalf("Encoder.Encode failed: %v", err)
	}
	if strings.Contains(buf.String(), `\u0026`) || strings.Contains(buf.String(), `\u003c`) {
		t.Fatalf("expected HTML characters unescaped with SetEscapeHTML(false), got %s", buf.String())
	}
}
