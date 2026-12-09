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
	"sync/atomic"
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

func TestTranslatePartialWhenAdapterFailsAfterCacheHit(t *testing.T) {
	var down atomic.Bool
	srv, logBuf := newTestServer(t, &mockLLMClient{fn: func(_ context.Context, lang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		if down.Load() {
			return nil, fmt.Errorf("%w: down", client.ErrUnavailable)
		}
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			txt := "[" + lang + "] " + it.Text
			out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
		}
		return out, nil
	}}, 10)

	post := func(body string) (*http.Response, map[string]any) {
		t.Helper()
		resp, err := http.Post(srv.URL+"/v1/translate", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var payload map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&payload)
		return resp, payload
	}

	if resp, _ := post(`{"target_lang":"es","items":[{"id":"1","text":"hello"}]}`); resp.StatusCode != 200 {
		t.Fatalf("priming request expected 200, got %d", resp.StatusCode)
	}

	down.Store(true)
	resp, payload := post(`{"target_lang":"es","items":[{"id":"1","text":"hello"},{"id":"2","text":"world"}]}`)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 partial, got %d %v", resp.StatusCode, payload)
	}
	items, _ := payload["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %v", payload)
	}
	first, _ := items[0].(map[string]any)
	second, _ := items[1].(map[string]any)
	if first["text"] != "[es] hello" || first["cached"] != true || first["error"] != nil {
		t.Fatalf("unexpected cached item %v", first)
	}
	if second["text"] != nil || second["cached"] != false || second["error"] != "unavailable" {
		t.Fatalf("unexpected failed item %v", second)
	}
	if !strings.Contains(logBuf.String(), "traducción parcial") || !strings.Contains(logBuf.String(), `"failed":1`) {
		t.Fatalf("expected partial warn log with failed=1, got %s", logBuf.String())
	}
	if strings.Contains(logBuf.String(), "world") || strings.Contains(logBuf.String(), "hello") {
		t.Fatalf("logs must not contain translated texts: %s", logBuf.String())
	}

	// Nada resuelto: sigue siendo 503 + Retry-After.
	resp, _ = post(`{"target_lang":"es","items":[{"id":"1","text":"brand new"}]}`)
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("expected 503 + Retry-After when nothing resolved, got %d", resp.StatusCode)
	}
}
