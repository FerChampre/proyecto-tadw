package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeOllama responde chat/completions con el contenido que arma reply a partir del
// pedido recibido. Guarda el último pedido para inspeccionarlo.
type fakeOllama struct {
	reply func(req chatRequest) (status int, body string)
	last  chatRequest
}

func (f *fakeOllama) start(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &f.last); err != nil {
			t.Errorf("pedido que no es JSON: %v", err)
		}
		status, payload := f.reply(f.last)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
	}))
	t.Cleanup(server.Close)
	return server
}

// chatBody envuelve content en una respuesta de chat/completions.
func chatBody(content string) string {
	body, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
	})
	return string(body)
}

func results(entries ...string) string {
	return `{` + strings.Join(entries, ",") + `}`
}

func entry(n, rating int, justification string) string {
	return fmt.Sprintf(`"%d": {"rating": %d, "justification": %q}`, n, rating, justification)
}

func items(n int) []Item {
	out := make([]Item, n)
	for i := range out {
		out[i] = Item{ID: fmt.Sprintf("id-%d", i), Text: fmt.Sprintf("texto %d", i)}
	}
	return out
}

func newProvider(server *httptest.Server) *OpenAI {
	return NewOpenAI(server.URL+"/v1", "modelo-de-test", 2)
}

func TestI1_RespuestaBienFormadaEnCualquierOrden(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(results(entry(3, 1, "c"), entry(1, 5, "a"), entry(2, 3, "b")))
	}}
	outputs, err := newProvider(fake.start(t)).Infer(context.Background(), items(3))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"5", "3", "1"}
	for i, out := range outputs {
		if string(out.Rating) != want[i] {
			t.Fatalf("posición %d: rating %s, want %s", i, out.Rating, want[i])
		}
	}
	// Al modelo local no se le pide justificación: la que devuelva se reemplaza por la fija.
	want0, _ := json.Marshal(LocalJustification)
	if string(outputs[0].Justification) != string(want0) {
		t.Fatalf("justificación %s", outputs[0].Justification)
	}
}

func TestLocalSoloNota_JustificacionFija(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(`{"1": {"rating": 4}, "3": {"rating": 2}}`)
	}}
	outputs, err := newProvider(fake.start(t)).Infer(context.Background(), items(3))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(LocalJustification)
	if string(outputs[0].Rating) != "4" || string(outputs[0].Justification) != string(want) ||
		string(outputs[2].Rating) != "2" || string(outputs[2].Justification) != string(want) {
		t.Fatalf("got %+v", outputs)
	}
	// La reseña que el modelo no devolvió sigue sin salida: vuelve invalid_output (I4).
	if outputs[1].Rating != nil || outputs[1].Justification != nil {
		t.Fatalf("ítem omitido con salida: %+v", outputs[1])
	}
}

func TestPedidoAlModelo(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(results(entry(1, 4, "x"), entry(2, 4, "y")))
	}}
	in := []Item{{ID: "6af3753e68313c9a2da138a5", Text: "Gran\npelícula,\r\n  muy  buena"}, {ID: "b", Text: "Mala"}}
	if _, err := newProvider(fake.start(t)).Infer(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	req := fake.last
	if req.Model != "modelo-de-test" || req.Temperature != 0 || req.MaxTokens != 2*maxTokensPerItem+maxTokensBase {
		t.Fatalf("pedido %+v", req)
	}
	if req.ResponseFormat.Type != "json_schema" || !req.ResponseFormat.JSONSchema.Strict {
		t.Fatalf("response_format %+v", req.ResponseFormat)
	}
	user := req.Messages[1].Content
	if user != "1. Gran película, muy buena\n2. Mala\n" {
		t.Fatalf("mensaje del usuario %q", user)
	}
	if strings.Contains(user, "6af3753e") || strings.Contains(req.Messages[0].Content, "6af3753e") {
		t.Fatal("el modelo no debe ver los ids")
	}
	// Al modelo local solo se le pide la nota: ni el prompt ni el esquema mencionan la
	// justificación.
	if req.Messages[0].Content != localSystemPrompt || strings.Contains(strings.ToLower(req.Messages[0].Content), "justification") {
		t.Fatalf("system prompt %q", req.Messages[0].Content)
	}
	schema := string(req.ResponseFormat.JSONSchema.Schema)
	for _, want := range []string{`"required":["1","2"]`, `"enum":[1,2,3,4,5]`, `"required":["rating"]`} {
		if !strings.Contains(schema, want) {
			t.Fatalf("esquema sin %s: %s", want, schema)
		}
	}
	if strings.Contains(schema, "justification") {
		t.Fatalf("el esquema del modelo local pide justificación: %s", schema)
	}
	// El modelo genera en el orden del esquema: la reseña 1 antes que la 2.
	if strings.Index(schema, `"1":`) > strings.Index(schema, `"2":`) {
		t.Fatalf("orden del esquema: %s", schema)
	}
	var parsed map[string]any
	if err := json.Unmarshal(req.ResponseFormat.JSONSchema.Schema, &parsed); err != nil {
		t.Fatalf("el esquema no es JSON: %v", err)
	}
}

func TestI4_ItemOmitidoQuedaSinSalida(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(results(entry(1, 4, "a"), entry(3, 2, "c")))
	}}
	outputs, err := newProvider(fake.start(t)).Infer(context.Background(), items(3))
	if err != nil {
		t.Fatal(err)
	}
	if outputs[1].Rating != nil || outputs[1].Justification != nil || string(outputs[2].Rating) != "2" {
		t.Fatalf("got %+v", outputs)
	}
}

func TestI5_ItemsDeMasSeIgnoran(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(results(entry(1, 4, "a"), entry(9, 1, "z"), `"x": {"rating": 5}`,
			`"02": {"rating": 5, "justification": "texto"}`, entry(2, 3, "b")))
	}}
	outputs, err := newProvider(fake.start(t)).Infer(context.Background(), items(2))
	if err != nil {
		t.Fatal(err)
	}
	if string(outputs[0].Rating) != "4" || string(outputs[1].Rating) != "3" {
		t.Fatalf("got %s, %s", outputs[0].Rating, outputs[1].Rating)
	}
}

func TestNotaCrudaPasaSinConvertir(t *testing.T) {
	// La validación estricta es de inference: el proveedor no convierte "4" en 4.
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(`{"1": {"rating": "4", "justification": "a"}}`)
	}}
	outputs, err := newProvider(fake.start(t)).Infer(context.Background(), items(1))
	if err != nil || string(outputs[0].Rating) != `"4"` {
		t.Fatalf("got %s, %v", outputs[0].Rating, err)
	}
}

func TestI8_ContenidoIlegible(t *testing.T) {
	for name, body := range map[string]string{
		"no es JSON":             chatBody("La película es buena, le pongo un 4."),
		"sin ninguna clave":      chatBody(`{"ratings": []}`),
		"no es objeto":           chatBody(`[{"rating": 4}]`),
		"cortado por max_tokens": chatBody(`{"1": {"rating": 4, "justif`),
		"no es chat/completions": `{"ok": true}`,
		"cuerpo que no es JSON":  `<html>`,
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeOllama{reply: func(chatRequest) (int, string) { return 200, body }}
			_, err := newProvider(fake.start(t)).Infer(context.Background(), items(2))
			if !errors.Is(err, ErrUnreadable) {
				t.Fatalf("err = %v, want ErrUnreadable", err)
			}
		})
	}
}

func TestBloqueDeCodigoSeTolera(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody("```json\n" + results(entry(1, 2, "a")) + "\n```")
	}}
	outputs, err := newProvider(fake.start(t)).Infer(context.Background(), items(1))
	if err != nil || string(outputs[0].Rating) != "2" {
		t.Fatalf("got %+v, %v", outputs, err)
	}
}

func TestI9_TimeoutEsNoDisponible(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := newProvider(server).Infer(ctx, items(1))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestCancelacionDesdeAfueraNoEsNoDisponible(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	_, err := newProvider(server).Infer(ctx, items(1))
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestI10_OllamaNoLevantado(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close() // nadie escucha: conexión rechazada
	_, err = NewOpenAI("http://"+addr+"/v1", "m", 1).Infer(context.Background(), items(1))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestErroresPorStatus(t *testing.T) {
	cases := []struct {
		status int
		want   error
	}{
		{500, ErrUnavailable},
		{502, ErrUnavailable},
		{503, ErrUnavailable},
		{404, ErrConfig}, // I11: el modelo no existe
		{400, ErrConfig},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			fake := &fakeOllama{reply: func(chatRequest) (int, string) {
				return tc.status, `{"error": {"message": "model \"x\" not found, try pulling it first"}}`
			}}
			_, err := newProvider(fake.start(t)).Infer(context.Background(), items(1))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestFakeRatingIgualAlDelSanitizer(t *testing.T) {
	// Valores calculados con default_rating de sanitizer/tests/support/fake_llm.py.
	for id, want := range map[string]int{"6af3753e68313c9a2da138a5": 1, "a": 1, "r1": 5} {
		if got := FakeRating(id); got != want {
			t.Fatalf("FakeRating(%q) = %d, want %d", id, got, want)
		}
	}
}

func TestFakeConContextoCancelado(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Fake{}).Infer(ctx, items(1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestEntradaQueNoEsObjetoQuedaSinSalida(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(`{"1": 4, "2": {"rating": 3, "justification": "b"}}`)
	}}
	outputs, err := newProvider(fake.start(t)).Infer(context.Background(), items(2))
	if err != nil || outputs[0].Rating != nil || string(outputs[1].Rating) != "3" {
		t.Fatalf("got %+v, %v", outputs, err)
	}
}

func TestTranslateValidoYPreserveTerms(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(`{"translation": "  Inception trata sobre sueños.  "}`)
	}}
	got, err := newProvider(fake.start(t)).Translate(context.Background(), "es", TranslationItem{
		ID:            "m1",
		Text:          "  Inception is about dreams. ",
		PreserveTerms: []string{"Inception", "INCEPTION", "Christopher Nolan"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "Inception trata sobre sueños." {
		t.Fatalf("got %q", got)
	}
	req := fake.last
	if req.Model != "modelo-de-test" || req.Temperature != 0 {
		t.Fatalf("req %+v", req)
	}
	if !strings.Contains(req.Messages[0].Content, "Spanish") ||
		!strings.Contains(req.Messages[0].Content, "Keep these exact terms verbatim without translating: Inception.") ||
		strings.Contains(req.Messages[0].Content, "Christopher Nolan") ||
		!strings.Contains(req.Messages[0].Content, `{"translation": "<translated text>"}`) ||
		!strings.Contains(req.Messages[0].Content, "no extra text") {
		t.Fatalf("system prompt inesperado: %q", req.Messages[0].Content)
	}
	if req.Messages[1].Content != "Inception is about dreams." {
		t.Fatalf("user prompt inesperado: %q", req.Messages[1].Content)
	}
	if req.ResponseFormat.Type != "json_schema" || !req.ResponseFormat.JSONSchema.Strict ||
		!strings.Contains(string(req.ResponseFormat.JSONSchema.Schema), `"translation"`) {
		t.Fatalf("response_format %+v", req.ResponseFormat)
	}
}

func TestTranslateOmitePreserveTermsAusentes(t *testing.T) {
	fake := &fakeOllama{reply: func(chatRequest) (int, string) {
		return 200, chatBody(`{"translation": "Tres hombres martillan sobre un yunque."}`)
	}}
	_, err := newProvider(fake.start(t)).Translate(context.Background(), "es", TranslationItem{
		ID:            "m2",
		Text:          "Three men hammer on an anvil and pass a bottle of beer around.",
		PreserveTerms: []string{"Blacksmith Scene", "   "},
	})
	if err != nil {
		t.Fatal(err)
	}
	sys := fake.last.Messages[0].Content
	if strings.Contains(sys, "Blacksmith Scene") || strings.Contains(sys, "Keep these exact terms") {
		t.Fatalf("el system prompt incluyó términos ausentes: %q", sys)
	}
}

func TestTranslateErrores(t *testing.T) {
	t.Run("json invalido -> ErrUnreadable", func(t *testing.T) {
		fake := &fakeOllama{reply: func(chatRequest) (int, string) {
			return 200, chatBody(`no es json`)
		}}
		_, err := newProvider(fake.start(t)).Translate(context.Background(), "es", TranslationItem{ID: "1", Text: "Hi"})
		if !errors.Is(err, ErrUnreadable) {
			t.Fatalf("err = %v, want ErrUnreadable", err)
		}
	})
	t.Run("traduccion vacia -> ErrUnreadable", func(t *testing.T) {
		fake := &fakeOllama{reply: func(chatRequest) (int, string) {
			return 200, chatBody(`{"translation": "   "}`)
		}}
		_, err := newProvider(fake.start(t)).Translate(context.Background(), "es", TranslationItem{ID: "1", Text: "Hi"})
		if !errors.Is(err, ErrUnreadable) {
			t.Fatalf("err = %v, want ErrUnreadable", err)
		}
	})
	t.Run("503 -> ErrUnavailable", func(t *testing.T) {
		fake := &fakeOllama{reply: func(chatRequest) (int, string) {
			return 503, `{"error": "busy"}`
		}}
		_, err := newProvider(fake.start(t)).Translate(context.Background(), "es", TranslationItem{ID: "1", Text: "Hi"})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	})
	t.Run("404 -> ErrConfig", func(t *testing.T) {
		fake := &fakeOllama{reply: func(chatRequest) (int, string) {
			return 404, `{"error": "model not found"}`
		}}
		_, err := newProvider(fake.start(t)).Translate(context.Background(), "es", TranslationItem{ID: "1", Text: "Hi"})
		if !errors.Is(err, ErrConfig) {
			t.Fatalf("err = %v, want ErrConfig", err)
		}
	})
	t.Run("idioma no soportado -> ErrConfig", func(t *testing.T) {
		fake := &fakeOllama{reply: func(chatRequest) (int, string) {
			t.Fatal("no debería invocar al modelo para idioma no soportado")
			return 500, ""
		}}
		for _, lang := range []string{"en", "pt", "de"} {
			_, err := newProvider(fake.start(t)).Translate(context.Background(), lang, TranslationItem{ID: "1", Text: "Hi"})
			if !errors.Is(err, ErrConfig) {
				t.Fatalf("lang=%s err = %v, want ErrConfig", lang, err)
			}
		}
	})
}

func TestFakeTranslate(t *testing.T) {
	got, err := (Fake{}).Translate(context.Background(), "es", TranslationItem{ID: "1", Text: "  Great film  "})
	if err != nil || got != "[es] Great film" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Fake{}).Translate(ctx, "es", TranslationItem{ID: "1", Text: "Hi"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

func TestOpenAIChatConYSinSchemaYVacio(t *testing.T) {
	var seenReq chatRequest
	fake := &fakeOllama{reply: func(req chatRequest) (int, string) {
		seenReq = req
		return 200, chatBody("Hola cinéfilo")
	}}
	p := newProvider(fake.start(t))

	out, err := p.Chat(context.Background(), ChatRequest{
		System:   "You talk about movies.",
		Messages: []ChatMessage{{Role: "user", Content: "Hi"}},
	})
	if err != nil || out != "Hola cinéfilo" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if seenReq.ResponseFormat != nil {
		t.Fatalf("expected nil ResponseFormat when schema is empty, got %+v", seenReq.ResponseFormat)
	}
	if len(seenReq.Messages) != 2 || seenReq.Messages[0].Role != "system" {
		t.Fatalf("unexpected messages: %+v", seenReq.Messages)
	}

	fake.reply = func(req chatRequest) (int, string) {
		seenReq = req
		return 200, chatBody(`{"intent":"search"}`)
	}
	out2, err := p.Chat(context.Background(), ChatRequest{
		Messages:       []ChatMessage{{Role: "user", Content: "space"}},
		ResponseSchema: json.RawMessage(`{"type":"object","properties":{"intent":{"type":"string"}},"required":["intent"]}`),
	})
	if err != nil || out2 != `{"intent":"search"}` {
		t.Fatalf("out2=%q err=%v", out2, err)
	}
	if seenReq.ResponseFormat == nil || seenReq.ResponseFormat.Type != "json_schema" {
		t.Fatalf("expected json_schema ResponseFormat, got %+v", seenReq.ResponseFormat)
	}

	fake.reply = func(chatRequest) (int, string) { return 200, chatBody("   ") }
	if _, err := p.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("empty content err=%v, want ErrUnreadable", err)
	}
}

func TestFakeChatDeterminista(t *testing.T) {
	textOut, err := (Fake{}).Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
	if err != nil || textOut == "" {
		t.Fatalf("textOut=%q err=%v", textOut, err)
	}
	jsonOut, err := (Fake{}).Chat(context.Background(), ChatRequest{
		Messages:       []ChatMessage{{Role: "user", Content: "hi"}},
		ResponseSchema: json.RawMessage(`{"type":"object"}`),
	})
	if err != nil || !strings.Contains(jsonOut, `"intent"`) {
		t.Fatalf("jsonOut=%q err=%v", jsonOut, err)
	}
}
