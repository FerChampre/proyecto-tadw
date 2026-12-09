package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dcic-flix26/chatbot/internal/chat"
	"dcic-flix26/chatbot/internal/clients"
)

type stubChatter struct {
	fn func(ctx context.Context, input chat.TurnInput) (chat.TurnOutput, error)
}

func (s stubChatter) Turn(ctx context.Context, input chat.TurnInput) (chat.TurnOutput, error) {
	return s.fn(ctx, input)
}

func TestHealthAndErrorEnvelopes(t *testing.T) {
	router := NewRouter(stubChatter{fn: func(_ context.Context, _ chat.TurnInput) (chat.TurnOutput, error) {
		return chat.TurnOutput{}, nil
	}}, nil)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("GET /health unexpected: status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec405 := httptest.NewRecorder()
	router.ServeHTTP(rec405, httptest.NewRequest(http.MethodGet, "/v1/chat", nil))
	if rec405.Code != http.StatusMethodNotAllowed || rec405.Header().Get("Allow") != "POST" {
		t.Fatalf("GET /v1/chat unexpected: status=%d allow=%q", rec405.Code, rec405.Header().Get("Allow"))
	}

	rec404 := httptest.NewRecorder()
	router.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/unknown", nil))
	if rec404.Code != http.StatusNotFound || !strings.Contains(rec404.Body.String(), `"not_found"`) {
		t.Fatalf("GET /unknown unexpected: status=%d body=%s", rec404.Code, rec404.Body.String())
	}
}

func TestPostChatValidationSuccessAnd503(t *testing.T) {
	var lastInput chat.TurnInput
	router := NewRouter(stubChatter{fn: func(_ context.Context, input chat.TurnInput) (chat.TurnOutput, error) {
		lastInput = input
		return chat.TurnOutput{Reply: "Te recomiendo Inception.", Movies: []clients.MovieSummary{}}, nil
	}}, nil)

	cases := []struct {
		name  string
		body  string
		field string
	}{
		{"empty body", "", "body"},
		{"unknown field", `{"message":"hola","extra":1}`, "body"},
		{"empty message", `{"message":"   "}`, "message"},
		{"long message", `{"message":"` + strings.Repeat("a", 1001) + `"}`, "message"},
		{"bad role", `{"message":"hola","history":[{"role":"system","content":"x"}]}`, "history"},
		{"bad lang", `{"message":"hola","lang":"fr"}`, "lang"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var payload map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &payload)
			errObj := payload["error"].(map[string]any)
			details := errObj["details"].(map[string]any)
			if errObj["code"] != ErrCodeInvalidRequest || details["field"] != tc.field {
				t.Fatalf("unexpected error payload: %v", payload)
			}
		})
	}

	reqOK := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"Hola","user_id":"usr_0001","lang":"en"}`))
	recOK := httptest.NewRecorder()
	router.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || lastInput.Lang != "en" || lastInput.UserID != "usr_0001" {
		t.Fatalf("unexpected OK response: status=%d body=%s input=%+v", recOK.Code, recOK.Body.String(), lastInput)
	}

	router503 := NewRouter(stubChatter{fn: func(_ context.Context, _ chat.TurnInput) (chat.TurnOutput, error) {
		return chat.TurnOutput{}, errors.Join(clients.ErrDependencyUnavailable, errors.New("llm down"))
	}}, nil)
	req503 := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"Hola"}`))
	rec503 := httptest.NewRecorder()
	router503.ServeHTTP(rec503, req503)
	if rec503.Code != http.StatusServiceUnavailable || rec503.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 503 with Retry-After, got status=%d headers=%v", rec503.Code, rec503.Header())
	}
}
