package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dcic-flix26/auditor/internal/domain"
	"dcic-flix26/auditor/internal/logging"
)

type fakeReader struct {
	summaryFn func(context.Context) (domain.Summary, error)
	listFn    func(context.Context, domain.RecordFilter) (domain.Page[domain.AuditRecord], error)
}

func (f *fakeReader) GetSummary(ctx context.Context) (domain.Summary, error) {
	return f.summaryFn(ctx)
}

func (f *fakeReader) ListRecords(ctx context.Context, filter domain.RecordFilter) (domain.Page[domain.AuditRecord], error) {
	return f.listFn(ctx, filter)
}

func TestHealthAndUnknownOrDisallowedRoutes(t *testing.T) {
	reader := &fakeReader{
		summaryFn: func(context.Context) (domain.Summary, error) {
			return domain.Summary{}, errors.New("mongo down")
		},
		listFn: func(context.Context, domain.RecordFilter) (domain.Page[domain.AuditRecord], error) {
			return domain.Page[domain.AuditRecord]{}, errors.New("mongo down")
		},
	}
	router := NewRouter(reader, logging.New(&bytes.Buffer{}))

	// /health returns 200 even when MongoDB fails
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("unexpected /health response: %d %s", rec.Code, rec.Body.String())
	}

	// Unknown routes -> 404 JSON not_found
	for _, path := range []string{"/v1/unknown", "/v1/records/123", "/foo"} {
		r := httptest.NewRecorder()
		router.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", path, r.Code)
		}
		var body map[string]map[string]any
		if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
			t.Fatalf("404 response not JSON for %s: %v", path, err)
		}
		if body["error"]["code"] != ErrCodeNotFound {
			t.Fatalf("expected code not_found for %s, got %v", path, body["error"]["code"])
		}
	}

	// Disallowed methods on defined routes -> 405 JSON invalid_request + Allow: GET
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/summary"},
		{http.MethodDelete, "/v1/records"},
		{http.MethodPut, "/health"},
	} {
		r := httptest.NewRecorder()
		router.ServeHTTP(r, httptest.NewRequest(tc.method, tc.path, nil))
		if r.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405 for %s %s, got %d", tc.method, tc.path, r.Code)
		}
		if r.Header().Get("Allow") != http.MethodGet {
			t.Fatalf("expected Allow: GET header for %s %s, got %q", tc.method, tc.path, r.Header().Get("Allow"))
		}
		var body map[string]map[string]any
		if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
			t.Fatalf("405 response not JSON for %s %s: %v", tc.method, tc.path, err)
		}
		if body["error"]["code"] != ErrCodeInvalidRequest {
			t.Fatalf("expected error.code=invalid_request, got %v", body["error"]["code"])
		}
	}
}

func TestGetSummaryEmptyPopulatedAndDependencyError(t *testing.T) {
	ts := time.Date(2026, 12, 4, 14, 3, 22, 450000000, time.UTC)

	// 1. Empty summary
	routerEmpty := NewRouter(&fakeReader{
		summaryFn: func(context.Context) (domain.Summary, error) {
			return domain.Summary{}, nil
		},
	}, logging.New(&bytes.Buffer{}))

	recEmpty := httptest.NewRecorder()
	routerEmpty.ServeHTTP(recEmpty, httptest.NewRequest(http.MethodGet, "/v1/summary", nil))
	if recEmpty.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recEmpty.Code)
	}
	var emptyBody map[string]any
	_ = json.Unmarshal(recEmpty.Body.Bytes(), &emptyBody)
	if emptyBody["total_records"] != float64(0) || emptyBody["last_record_at"] != nil {
		t.Fatalf("unexpected empty summary JSON: %#v", emptyBody)
	}
	if arr, ok := emptyBody["by_category"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("expected empty array by_category, got %#v", emptyBody["by_category"])
	}

	// 2. Populated summary
	routerPop := NewRouter(&fakeReader{
		summaryFn: func(context.Context) (domain.Summary, error) {
			return domain.Summary{
				TotalRecords: 6,
				ByCategory: []domain.SummaryEntry{
					{Category: "invalid_year", Action: "normalized", Count: 3},
					{Category: "missing_rating", Action: "deleted", Count: 1},
					{Category: "missing_rating", Action: "imputed", Count: 2},
				},
				LastRecordAt: &ts,
			}, nil
		},
	}, logging.New(&bytes.Buffer{}))

	recPop := httptest.NewRecorder()
	routerPop.ServeHTTP(recPop, httptest.NewRequest(http.MethodGet, "/v1/summary", nil))
	if recPop.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recPop.Code)
	}
	var popBody map[string]any
	_ = json.Unmarshal(recPop.Body.Bytes(), &popBody)
	if popBody["total_records"] != float64(6) || popBody["last_record_at"] != "2026-12-04T14:03:22.450Z" {
		t.Fatalf("unexpected populated summary JSON: %#v", popBody)
	}

	// 3. MongoDB timeout/error -> 503 dependency_unavailable + Retry-After + error log
	var logBuf bytes.Buffer
	routerErr := NewRouter(&fakeReader{
		summaryFn: func(context.Context) (domain.Summary, error) {
			return domain.Summary{}, context.DeadlineExceeded
		},
	}, logging.New(&logBuf))

	recErr := httptest.NewRecorder()
	routerErr.ServeHTTP(recErr, httptest.NewRequest(http.MethodGet, "/v1/summary", nil))
	if recErr.Code != http.StatusServiceUnavailable || recErr.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 503 with Retry-After, got %d headers=%v", recErr.Code, recErr.Header())
	}
	var errBody map[string]map[string]any
	_ = json.Unmarshal(recErr.Body.Bytes(), &errBody)
	if errBody["error"]["code"] != ErrCodeDependencyUnavailable {
		t.Fatalf("expected dependency_unavailable, got %v", errBody["error"]["code"])
	}
	if !strings.Contains(logBuf.String(), `"level":"error"`) {
		t.Fatalf("expected error log line, got %s", logBuf.String())
	}
}

func TestGetRecordsFiltersPaginationAndValidation(t *testing.T) {
	var capturedFilter domain.RecordFilter
	docID := "573a13a4f29313caabd10527"
	ts := time.Date(2026, 12, 4, 14, 3, 22, 120000000, time.UTC)

	router := NewRouter(&fakeReader{
		listFn: func(_ context.Context, filter domain.RecordFilter) (domain.Page[domain.AuditRecord], error) {
			capturedFilter = filter
			if filter.DocumentID == "573a13a4f29313caabd99999" {
				return domain.Page[domain.AuditRecord]{
					Items:    []domain.AuditRecord{},
					Page:     filter.Page,
					PageSize: filter.PageSize,
					Total:    0,
				}, nil
			}
			return domain.Page[domain.AuditRecord]{
				Items: []domain.AuditRecord{{
					RecordID:      "11111111-2222-5333-8444-555555555555",
					Category:      "orphan_review",
					Action:        "deleted",
					Collection:    "reviews",
					DocumentID:    docID,
					Field:         nil,
					Before:        map[string]any{"user_email": "usr_0042@example.com", "comment": "Pride & Prejudice <3"},
					After:         "Pride & Prejudice <3",
					Source:        "rule",
					Justification: nil,
					OccurredAt:    ts,
				}},
				Page:     filter.Page,
				PageSize: filter.PageSize,
				Total:    1,
			}, nil
		},
	}, logging.New(&bytes.Buffer{}))

	// 1. Combined filters ignoring empty filter params
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(
		http.MethodGet,
		"/v1/records?source=llm&category=missing_rating&collection=&action=&document_id=",
		nil,
	))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	if capturedFilter.Source != "llm" || capturedFilter.Category != "missing_rating" ||
		capturedFilter.Collection != "" || capturedFilter.Action != "" || capturedFilter.DocumentID != "" ||
		capturedFilter.Page != 1 || capturedFilter.PageSize != 24 {
		t.Fatalf("unexpected parsed filter: %+v", capturedFilter)
	}

	var pageResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &pageResp)
	items := pageResp["items"].([]any)
	item := items[0].(map[string]any)
	requiredKeys := []string{
		"record_id", "category", "action", "collection", "document_id",
		"field", "before", "after", "source", "justification", "llm_input", "occurred_at",
	}
	for _, key := range requiredKeys {
		if _, exists := item[key]; !exists {
			t.Fatalf("expected explicit key %q in AuditRecord JSON, got %#v", key, item)
		}
	}
	if item["occurred_at"] != "2026-12-04T14:03:22.120Z" {
		t.Fatalf("unexpected occurred_at: %v", item["occurred_at"])
	}
	beforeMap := item["before"].(map[string]any)
	if beforeMap["user_email"] != "usr_0042@example.com" {
		t.Fatalf("expected user_email preserved in before, got %#v", beforeMap)
	}
	rawBody := rec.Body.String()
	if strings.Contains(rawBody, `\u0026`) || strings.Contains(rawBody, `\u003c`) {
		t.Fatalf("expected HTTP JSON body without HTML escaping, got %s", rawBody)
	}
	if !strings.Contains(rawBody, `"Pride & Prejudice <3"`) {
		t.Fatalf("expected literal string in HTTP JSON body, got %s", rawBody)
	}

	// 2. Valid hex document_id without records -> 200 empty page
	recEmptyDoc := httptest.NewRecorder()
	router.ServeHTTP(recEmptyDoc, httptest.NewRequest(http.MethodGet, "/v1/records?document_id=573a13a4f29313caabd99999", nil))
	if recEmptyDoc.Code != http.StatusOK {
		t.Fatalf("expected 200 for empty document_id match, got %d", recEmptyDoc.Code)
	}

	// 3. Invalid filter or pagination parameters -> 400 invalid_request with details.field
	badQueries := []struct {
		query string
		field string
	}{
		{"category=unknown", "category"},
		{"action=updated", "action"},
		{"collection=users", "collection"},
		{"source=manual", "source"},
		{"document_id=no-hex", "document_id"},
		{"document_id=573A13A4F29313CAABD10527", "document_id"},
		{"page=", "page"},
		{"page=0", "page"},
		{"page_size=", "page_size"},
		{"page_size=101", "page_size"},
		{"category=missing_rating&category=invalid_year", "category"},
	}
	for _, tc := range badQueries {
		r := httptest.NewRecorder()
		router.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/v1/records?"+tc.query, nil))
		if r.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d", tc.query, r.Code)
		}
		var errBody map[string]map[string]any
		_ = json.Unmarshal(r.Body.Bytes(), &errBody)
		if errBody["error"]["code"] != ErrCodeInvalidRequest {
			t.Fatalf("expected invalid_request for %s, got %v", tc.query, errBody["error"]["code"])
		}
		details := errBody["error"]["details"].(map[string]any)
		if details["field"] != tc.field {
			t.Fatalf("expected details.field=%q for %s, got %v", tc.field, tc.query, details["field"])
		}
	}

	// 4. MongoDB failure on /v1/records -> 503 dependency_unavailable + Retry-After
	routerErr := NewRouter(&fakeReader{
		listFn: func(context.Context, domain.RecordFilter) (domain.Page[domain.AuditRecord], error) {
			return domain.Page[domain.AuditRecord]{}, errors.New("connection lost")
		},
	}, logging.New(&bytes.Buffer{}))
	rErr := httptest.NewRecorder()
	routerErr.ServeHTTP(rErr, httptest.NewRequest(http.MethodGet, "/v1/records", nil))
	if rErr.Code != http.StatusServiceUnavailable || rErr.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 503 with Retry-After, got %d", rErr.Code)
	}
}

func TestPanicRecoveryReturnsInternalErrorJSON(t *testing.T) {
	var logBuf bytes.Buffer
	router := NewRouter(&fakeReader{
		summaryFn: func(context.Context) (domain.Summary, error) {
			panic("boom")
		},
	}, logging.New(&logBuf))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/summary", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on panic, got %d", rec.Code)
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected application/json Content-Type, got %q", rec.Header().Get("Content-Type"))
	}
	var errBody map[string]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("expected JSON error body on panic, got %v: %s", err, rec.Body.String())
	}
	if errBody["error"]["code"] != ErrCodeInternal {
		t.Fatalf("expected error.code=%q, got %v", ErrCodeInternal, errBody["error"]["code"])
	}
	if !strings.Contains(logBuf.String(), `"level":"error"`) || !strings.Contains(logBuf.String(), "boom") {
		t.Fatalf("expected structured error log with panic details, got %s", logBuf.String())
	}
}
