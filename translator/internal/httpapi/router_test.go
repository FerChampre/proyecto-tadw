package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dcic-flix26/translator/internal/cache"
	"dcic-flix26/translator/internal/client"
	"dcic-flix26/translator/internal/logging"
	"dcic-flix26/translator/internal/translation"
)

type mockLLMClient struct {
	fn func(ctx context.Context, targetLang string, items []client.TranslateItem) ([]client.TranslateResult, error)
}

func (m *mockLLMClient) Translate(ctx context.Context, targetLang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
	if m.fn != nil {
		return m.fn(ctx, targetLang, items)
	}
	out := make([]client.TranslateResult, len(items))
	for i, it := range items {
		txt := fmt.Sprintf("[%s] %s", targetLang, it.Text)
		out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
	}
	return out, nil
}

func newTestServer(t *testing.T, llmClient client.LLMAdapterClient, maxItems int) (*httptest.Server, *bytes.Buffer) {
	t.Helper()
	var logBuf bytes.Buffer
	logger := logging.NewWithLevel(&logBuf, slog.LevelInfo)
	store, err := cache.OpenSQLite(filepath.Join(t.TempDir(), "test.db"), 1000, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	svc := translation.New(store, llmClient, 20, time.Second, logger)
	srv := httptest.NewServer(NewRouter(svc, maxItems, logger))
	t.Cleanup(srv.Close)
	return srv, &logBuf
}

func TestHealthAndMethodAndNotFoundEnvelopes(t *testing.T) {
	srv, _ := newTestServer(t, &mockLLMClient{}, 100)

	r, err := http.Get(srv.URL + "/health")
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("GET /health err=%v status=%v", err, r)
	}
	r.Body.Close()

	r405h, err := http.Post(srv.URL+"/health", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r405h.Body.Close()
	if r405h.StatusCode != 405 || r405h.Header.Get("Allow") != "GET" {
		t.Fatalf("POST /health status=%d allow=%q", r405h.StatusCode, r405h.Header.Get("Allow"))
	}

	r405t, err := http.Get(srv.URL + "/v1/translate")
	if err != nil {
		t.Fatal(err)
	}
	defer r405t.Body.Close()
	if r405t.StatusCode != 405 || r405t.Header.Get("Allow") != "POST" {
		t.Fatalf("GET /v1/translate status=%d allow=%q", r405t.StatusCode, r405t.Header.Get("Allow"))
	}

	r404, err := http.Get(srv.URL + "/v1/unknown")
	if err != nil {
		t.Fatal(err)
	}
	defer r404.Body.Close()
	var errPayload map[string]map[string]any
	_ = json.NewDecoder(r404.Body).Decode(&errPayload)
	if r404.StatusCode != 404 || errPayload["error"]["code"] != "not_found" {
		t.Fatalf("GET /v1/unknown status=%d body=%v", r404.StatusCode, errPayload)
	}
}

func TestTranslateHappyPathCacheAndErrors(t *testing.T) {
	srv, logBuf := newTestServer(t, &mockLLMClient{}, 10)

	// 1. Primera llamada -> cached: false
	resp1, err := http.Post(srv.URL+"/v1/translate", "application/json", strings.NewReader(`{
		"target_lang": "es",
		"items": [{"id": "p1", "text": "A hero rises.", "preserve_terms": ["Inception"]}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp1.Body.Close()
	var body1 map[string]any
	_ = json.NewDecoder(resp1.Body).Decode(&body1)
	items1 := body1["items"].([]any)
	it1 := items1[0].(map[string]any)
	if resp1.StatusCode != 200 || it1["text"] != "[es] A hero rises." || it1["cached"] != false || it1["error"] != nil {
		t.Fatalf("resp1=%d body=%v", resp1.StatusCode, body1)
	}

	// 2. Segunda llamada idéntica -> cached: true
	resp2, err := http.Post(srv.URL+"/v1/translate", "application/json", strings.NewReader(`{
		"target_lang": "es",
		"items": [{"id": "p1", "text": "A hero rises.", "preserve_terms": ["Inception"]}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var body2 map[string]any
	_ = json.NewDecoder(resp2.Body).Decode(&body2)
	it2 := body2["items"].([]any)[0].(map[string]any)
	if resp2.StatusCode != 200 || it2["cached"] != true || it2["text"] != "[es] A hero rises." {
		t.Fatalf("resp2=%d body=%v", resp2.StatusCode, body2)
	}

	// Logs no contienen el texto crudo
	if strings.Contains(logBuf.String(), "A hero rises.") {
		t.Fatalf("logs leaked raw text: %s", logBuf.String())
	}

	// 3. Bypass para "en" -> 200 con cached: false y texto original
	respEn, err := http.Post(srv.URL+"/v1/translate", "application/json", strings.NewReader(`{
		"target_lang": "en",
		"items": [{"id": "p1", "text": "  Keep original  "}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	defer respEn.Body.Close()
	var bodyEn map[string]any
	_ = json.NewDecoder(respEn.Body).Decode(&bodyEn)
	itEn := bodyEn["items"].([]any)[0].(map[string]any)
	if respEn.StatusCode != 200 || itEn["cached"] != false || itEn["text"] != "  Keep original  " || itEn["error"] != nil {
		t.Fatalf("respEn=%d body=%v", respEn.StatusCode, bodyEn)
	}

	// Validaciones 400
	badCases := []struct {
		body, field string
	}{
		{`{"target_lang":"pt","items":[{"id":"1","text":"hi"}]}`, "target_lang"},
		{`{"target_lang":"fr","items":[{"id":"1","text":"hi"}]}`, "target_lang"},
		{`{"target_lang":"it","items":[{"id":"1","text":"hi"}]}`, "target_lang"},
		{`{"target_lang":"de","items":[{"id":"1","text":"hi"}]}`, "target_lang"},
		{`{"target_lang":"jp","items":[{"id":"1","text":"hi"}]}`, "target_lang"},
		{`{"target_lang":"ES","items":[{"id":"1","text":"hi"}]}`, "target_lang"},
		{`{"target_lang":"es","items":[]} {}`, "body"},
		{`{"target_lang":"es","items":[]}`, "items"},
		{`{"target_lang":"es","items":[{"id":"a","text":"hi"},{"id":"a","text":"bye"}]}`, "items[1].id"},
		{`{"target_lang":"es","items":[{"id":"a","text":"  "}]}`, "items[0].text"},
	}
	for _, tc := range badCases {
		rb, err := http.Post(srv.URL+"/v1/translate", "application/json", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		var p map[string]map[string]any
		_ = json.NewDecoder(rb.Body).Decode(&p)
		rb.Body.Close()
		details, _ := p["error"]["details"].(map[string]any)
		if rb.StatusCode != 400 || p["error"]["code"] != "invalid_request" || details["field"] != tc.field {
			t.Fatalf("body=%s status=%d payload=%v want field=%s", tc.body, rb.StatusCode, p, tc.field)
		}
	}

	// 503 y 500 desde llm-adapter
	srv503, _ := newTestServer(t, &mockLLMClient{fn: func(context.Context, string, []client.TranslateItem) ([]client.TranslateResult, error) {
		return nil, fmt.Errorf("%w: down", client.ErrUnavailable)
	}}, 10)
	r503, err := http.Post(srv503.URL+"/v1/translate", "application/json", strings.NewReader(`{"target_lang":"es","items":[{"id":"1","text":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer r503.Body.Close()
	if r503.StatusCode != 503 || r503.Header.Get("Retry-After") == "" {
		t.Fatalf("expected 503 + Retry-After, got %d %q", r503.StatusCode, r503.Header.Get("Retry-After"))
	}

	srv500, _ := newTestServer(t, &mockLLMClient{fn: func(context.Context, string, []client.TranslateItem) ([]client.TranslateResult, error) {
		return nil, fmt.Errorf("%w: bad model", client.ErrConfig)
	}}, 10)
	r500, err := http.Post(srv500.URL+"/v1/translate", "application/json", strings.NewReader(`{"target_lang":"es","items":[{"id":"1","text":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer r500.Body.Close()
	if r500.StatusCode != 500 {
		t.Fatalf("expected 500, got %d", r500.StatusCode)
	}
}
