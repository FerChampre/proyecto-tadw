package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeGemini es un servidor que guarda el último pedido y responde con reply.
type fakeGemini struct {
	reply func(r *http.Request) (int, string)

	path string
	key  string
	body map[string]any
}

func (f *fakeGemini) start(t *testing.T) *Gemini {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		f.path = r.URL.Path
		f.key = r.Header.Get("x-goog-api-key")
		f.body = nil
		_ = json.Unmarshal(raw, &f.body)
		status, body := f.reply(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return NewGemini(server.URL+"/v1beta", "gemini-test", "clave-secreta")
}

func geminiBody(finish string, parts ...string) string {
	encoded := make([]string, len(parts))
	for i, p := range parts {
		encoded[i] = p
	}
	return `{"candidates":[{"content":{"role":"model","parts":[` + strings.Join(encoded, ",") +
		`]},"finishReason":"` + finish + `"}]}`
}

func textPart(s string) string {
	raw, _ := json.Marshal(map[string]any{"text": s})
	return string(raw)
}

func thoughtPart(s string) string {
	raw, _ := json.Marshal(map[string]any{"text": s, "thought": true})
	return string(raw)
}

var twoItems = []Item{{ID: "a", Text: "Gran\npelícula"}, {ID: "b", Text: "Mala"}}

const twoResults = `{"1":{"rating":5,"justification":"Elogia la película."},"2":{"rating":1,"justification":"La critica."}}`

func TestGeminiFormaDelPedido(t *testing.T) {
	fake := &fakeGemini{reply: func(*http.Request) (int, string) { return 200, geminiBody("STOP", textPart(twoResults)) }}
	outputs, err := fake.start(t).Infer(context.Background(), twoItems)
	if err != nil {
		t.Fatal(err)
	}
	if fake.path != "/v1beta/models/gemini-test:generateContent" || fake.key != "clave-secreta" {
		t.Fatalf("path %q, key %q", fake.path, fake.key)
	}
	if _, ok := fake.body["temperature"]; ok {
		t.Fatal("no debe mandar temperature")
	}
	config := fake.body["generationConfig"].(map[string]any)
	if _, ok := config["temperature"]; ok {
		t.Fatal("no debe mandar temperature")
	}
	if config["responseMimeType"] != "application/json" || config["maxOutputTokens"] != float64(2*256+512) {
		t.Fatalf("generationConfig %v", config)
	}
	if _, ok := config["thinkingConfig"]; ok {
		t.Fatal("no debe mandar thinkingConfig")
	}
	schema, _ := json.Marshal(config["responseJsonSchema"])
	for _, want := range []string{`"required":["1","2"]`, `"enum":[1,2,3,4,5]`, `"additionalProperties":false`,
		`"required":["rating","justification"]`, `"maxLength":120`} {
		if !strings.Contains(string(schema), want) {
			t.Fatalf("esquema sin %s: %s", want, schema)
		}
	}
	// A Gemini se le sigue pidiendo la justificación, después de la nota (plan §4.3). El
	// orden se mira en el esquema crudo: schema se re-serializó desde un map.
	if raw := string(Schema(2)); strings.Index(raw, `"rating"`) > strings.Index(raw, `"justification"`) ||
		strings.Index(raw, `"1":`) > strings.Index(raw, `"2":`) {
		t.Fatalf("orden del esquema: %s", raw)
	}
	system := fake.body["systemInstruction"].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"]
	if system != systemPrompt {
		t.Fatalf("systemInstruction %v", system)
	}
	user := fake.body["contents"].([]any)[0].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"]
	if user != "1. Gran película\n2. Mala\n" {
		t.Fatalf("contents %q", user)
	}
	if len(outputs) != 2 || string(outputs[0].Rating) != "5" || string(outputs[1].Justification) != `"La critica."` {
		t.Fatalf("outputs %+v", outputs)
	}
}

func TestGeminiSaltaLasPartesDePensamiento(t *testing.T) {
	half := len(twoResults) / 2
	fake := &fakeGemini{reply: func(*http.Request) (int, string) {
		return 200, geminiBody("STOP", thoughtPart("pienso {no es json}"), textPart(twoResults[:half]), textPart(twoResults[half:]))
	}}
	outputs, err := fake.start(t).Infer(context.Background(), twoItems)
	if err != nil || len(outputs) != 2 || string(outputs[1].Rating) != "1" {
		t.Fatalf("outputs %+v, err %v", outputs, err)
	}
}

func TestGeminiRespuestasIlegibles(t *testing.T) {
	for name, body := range map[string]string{
		"MAX_TOKENS":      geminiBody("MAX_TOKENS", textPart(`{"1":{"rating":5`)),
		"SAFETY":          geminiBody("SAFETY"),
		"MALFORMED":       geminiBody("MALFORMED_RESPONSE", textPart(twoResults)),
		"bloqueado":       `{"promptFeedback":{"blockReason":"SAFETY"}}`,
		"sin candidatos":  `{"candidates":[]}`,
		"no es JSON":      geminiBody("STOP", textPart("hola")),
		"cuerpo inválido": `esto no es JSON`,
	} {
		fake := &fakeGemini{reply: func(*http.Request) (int, string) { return 200, body }}
		_, err := fake.start(t).Infer(context.Background(), twoItems)
		if !errors.Is(err, ErrUnreadable) {
			t.Fatalf("%s: err = %v, want ErrUnreadable", name, err)
		}
	}
}

func TestGemini429Diario(t *testing.T) {
	body := `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","details":[` +
		`{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]},` +
		`{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"34s"}]}}`
	fake := &fakeGemini{reply: func(*http.Request) (int, string) { return 429, body }}
	_, err := fake.start(t).Infer(context.Background(), twoItems)
	var quota *QuotaError
	if !errors.As(err, &quota) || !quota.Daily || quota.RetryAfter != 34*time.Second {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(err, ErrUnavailable) {
		t.Fatal("un QuotaError tiene que ser ErrUnavailable")
	}
}

func TestGemini429PorMinuto(t *testing.T) {
	body := `{"error":{"code":429,"details":[` +
		`{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaId":"GenerateRequestsPerMinutePerProjectPerModel-FreeTier"}]},` +
		`{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"12.5s"}]}}`
	fake := &fakeGemini{reply: func(*http.Request) (int, string) { return 429, body }}
	_, err := fake.start(t).Infer(context.Background(), twoItems)
	var quota *QuotaError
	if !errors.As(err, &quota) || quota.Daily || quota.RetryAfter != 12500*time.Millisecond {
		t.Fatalf("err = %v", err)
	}
}

func TestGemini429SinDetalles(t *testing.T) {
	fake := &fakeGemini{reply: func(*http.Request) (int, string) { return 429, "demasiados pedidos" }}
	_, err := fake.start(t).Infer(context.Background(), twoItems)
	var quota *QuotaError
	if !errors.As(err, &quota) || quota.Daily || quota.RetryAfter != 0 {
		t.Fatalf("err = %v", err)
	}
}

func TestGeminiErroresHTTP(t *testing.T) {
	for status, want := range map[int]error{
		500: ErrUnavailable, 503: ErrUnavailable, 408: ErrUnavailable,
		400: ErrConfig, 403: ErrConfig, 404: ErrConfig,
	} {
		fake := &fakeGemini{reply: func(*http.Request) (int, string) { return status, `{"error":{"message":"x"}}` }}
		_, err := fake.start(t).Infer(context.Background(), twoItems)
		if !errors.Is(err, want) {
			t.Fatalf("status %d: err = %v, want %v", status, err, want)
		}
		var quota *QuotaError
		if errors.As(err, &quota) {
			t.Fatalf("status %d: no es un 429", status)
		}
	}
}

func TestGeminiTimeoutYCancelacion(t *testing.T) {
	release := make(chan struct{})
	fake := &fakeGemini{reply: func(*http.Request) (int, string) { <-release; return 200, "" }}
	g := fake.start(t)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := g.Infer(ctx, twoItems); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("timeout: err = %v, want ErrUnavailable", err)
	}

	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := g.Infer(ctx, twoItems); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelado: err = %v, want context.Canceled", err)
	}
}

func TestGeminiConexionRechazadaEsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	_, err := NewGemini(url, "m", "clave-secreta").Infer(context.Background(), twoItems)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "clave-secreta") {
		t.Fatal("el error no debe contener la key")
	}
}

func TestPromptPideUnaOracionSinComillas(t *testing.T) {
	for _, want := range []string{"justification in English", "18 words", "120 characters", "ending in a period", "Never use double quotes"} {
		if !strings.Contains(systemPrompt, want) {
			t.Fatalf("el prompt no contiene %q", want)
		}
	}
}

func TestGeminiChatMapeaRolesYSchemaOpcional(t *testing.T) {
	fg := &fakeGemini{reply: func(*http.Request) (int, string) {
		return 200, geminiBody("STOP", textPart(`{"reply":"Te recomiendo Inception."}`))
	}}
	g := fg.start(t)

	out, err := g.Chat(context.Background(), ChatRequest{
		System: "Sos cinéfilo.",
		Messages: []ChatMessage{
			{Role: "user", Content: "Hola"},
			{Role: "assistant", Content: "¡Hola!"},
			{Role: "user", Content: "Algo de Nolan"},
		},
		ResponseSchema: json.RawMessage(`{"type":"object","properties":{"reply":{"type":"string"}},"required":["reply"]}`),
		MaxTokens:      256,
	})
	if err != nil {
		t.Fatalf("Chat err = %v", err)
	}
	if out != `{"reply":"Te recomiendo Inception."}` {
		t.Fatalf("out = %q", out)
	}
	contents, _ := fg.body["contents"].([]any)
	if len(contents) != 3 {
		t.Fatalf("contents len = %d", len(contents))
	}
	if contents[1].(map[string]any)["role"] != "model" {
		t.Fatalf("assistant role mapped to %v, want model", contents[1].(map[string]any)["role"])
	}
	genCfg := fg.body["generationConfig"].(map[string]any)
	if genCfg["responseMimeType"] != "application/json" || genCfg["responseJsonSchema"] == nil {
		t.Fatalf("expected schema in generationConfig: %v", genCfg)
	}

	// Sin ResponseSchema ni System no envía responseMimeType, responseJsonSchema ni systemInstruction.
	fg.reply = func(*http.Request) (int, string) {
		return 200, geminiBody("STOP", textPart("Texto libre"))
	}
	out2, err := g.Chat(context.Background(), ChatRequest{
		Messages: []ChatMessage{{Role: "user", Content: "Hola"}},
	})
	if err != nil || out2 != "Texto libre" {
		t.Fatalf("out2=%q err=%v", out2, err)
	}
	if _, hasSys := fg.body["systemInstruction"]; hasSys {
		t.Fatalf("unexpected systemInstruction when System is empty: %v", fg.body["systemInstruction"])
	}
	genCfg2 := fg.body["generationConfig"].(map[string]any)
	if _, hasMime := genCfg2["responseMimeType"]; hasMime {
		t.Fatalf("unexpected responseMimeType without schema: %v", genCfg2)
	}
}

func TestGeminiChat429Y5xx(t *testing.T) {
	fg := &fakeGemini{reply: func(*http.Request) (int, string) {
		return 429, `{"error":{"code":429,"details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"12s"}]}}`
	}}
	g := fg.start(t)
	_, err := g.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "Hi"}}})
	var qerr *QuotaError
	if !errors.As(err, &qerr) || qerr.RetryAfter != 12*time.Second {
		t.Fatalf("expected QuotaError(12s), got %v", err)
	}

	fg.reply = func(*http.Request) (int, string) { return 503, "busy" }
	_, err = g.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "Hi"}}})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}

func TestGeminiChatAplicaPisoDeTokensParaPensamiento(t *testing.T) {
	fg := &fakeGemini{reply: func(*http.Request) (int, string) {
		return 200, geminiBody("STOP", textPart(`{"intent":"search"}`))
	}}
	g := fg.start(t)
	_, err := g.Chat(context.Background(), ChatRequest{
		Messages:  []ChatMessage{{Role: "user", Content: "piratas"}},
		MaxTokens: 80,
	})
	if err != nil {
		t.Fatalf("Chat err = %v", err)
	}
	genCfg := fg.body["generationConfig"].(map[string]any)
	if got := genCfg["maxOutputTokens"].(float64); got < float64(minGeminiChatTokens) {
		t.Fatalf("expected maxOutputTokens >= %d to allow thinking tokens, got %v", minGeminiChatTokens, got)
	}
}
