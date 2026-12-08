package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"dcic-flix26/llm-adapter/internal/chat"
	"dcic-flix26/llm-adapter/internal/concurrency"
	"dcic-flix26/llm-adapter/internal/inference"
	"dcic-flix26/llm-adapter/internal/logging"
	"dcic-flix26/llm-adapter/internal/provider"
	"dcic-flix26/llm-adapter/internal/remotegate"
	"dcic-flix26/llm-adapter/internal/translation"
)

// capture es un proveedor que guarda lo que recibe y responde con fake.
type capture struct {
	mu           sync.Mutex
	received     []provider.Item
	transItems   []provider.TranslationItem
	chatReqs     []provider.ChatRequest
	err          error
	panics       bool
	translateErr error
	chatErr      error
}

func (c *capture) Infer(ctx context.Context, items []provider.Item) ([]provider.Output, error) {
	c.mu.Lock()
	c.received = append(c.received, items...)
	c.mu.Unlock()
	if c.panics {
		panic("bug")
	}
	if c.err != nil {
		return nil, c.err
	}
	return provider.Fake{}.Infer(ctx, items)
}

func (c *capture) Translate(ctx context.Context, targetLang string, item provider.TranslationItem) (string, error) {
	c.mu.Lock()
	c.transItems = append(c.transItems, item)
	c.mu.Unlock()
	if c.panics {
		panic("bug")
	}
	if c.translateErr != nil {
		return "", c.translateErr
	}
	if c.err != nil {
		return "", c.err
	}
	return provider.Fake{}.Translate(ctx, targetLang, item)
}

func (c *capture) Chat(ctx context.Context, req provider.ChatRequest) (string, error) {
	c.mu.Lock()
	c.chatReqs = append(c.chatReqs, req)
	c.mu.Unlock()
	if c.panics {
		panic("bug")
	}
	if c.chatErr != nil {
		return "", c.chatErr
	}
	if c.err != nil {
		return "", c.err
	}
	return provider.Fake{}.Chat(ctx, req)
}

// got devuelve una copia de lo recibido, con el lock tomado.
func (c *capture) got() []provider.Item {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]provider.Item(nil), c.received...)
}

func (c *capture) gotTranslated() []provider.TranslationItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]provider.TranslationItem(nil), c.transItems...)
}

type env struct {
	server *httptest.Server
	logs   *syncWriter
}

func newEnv(t *testing.T, p *capture, batchSize int) env {
	t.Helper()
	logs := &syncWriter{}
	logger := logging.NewWithLevel(logs, slog.LevelInfo)
	sem := concurrency.NewSemaphore(2)
	service := inference.NewWithSemaphore(p, 5, sem, 2*time.Second, logger)
	transService := translation.New(p, sem, 2*time.Second, logger)
	chatService := chat.New(p, "fake", sem, 2*time.Second, true, logger)
	server := httptest.NewServer(NewRouterWithChat(service, transService, chatService, batchSize, logger))
	t.Cleanup(server.Close)
	return env{server: server, logs: logs}
}

type syncWriter struct {
	mu sync.Mutex
	w  bytes.Buffer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func (s *syncWriter) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.String()
}

func (e env) post(t *testing.T, body string) (*http.Response, map[string]any) {
	t.Helper()
	resp, err := http.Post(e.server.URL+"/v1/rating-inference", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("respuesta que no es JSON: %v", err)
	}
	return resp, payload
}

func requestBody(n int, text string) string {
	items := make([]map[string]string, n)
	for i := range items {
		items[i] = map[string]string{"id": fmt.Sprintf("r%d", i), "text": text}
	}
	body, _ := json.Marshal(map[string]any{"items": items})
	return string(body)
}

func errorField(t *testing.T, payload map[string]any) (code, field string) {
	t.Helper()
	body, ok := payload["error"].(map[string]any)
	if !ok {
		t.Fatalf("sin el formato de 03 §4.1: %v", payload)
	}
	details, _ := body["details"].(map[string]any)
	field, _ = details["field"].(string)
	code, _ = body["code"].(string)
	if msg, _ := body["message"].(string); msg == "" {
		t.Fatalf("error sin message: %v", payload)
	}
	return code, field
}

func TestS4_HealthNoConsultaAlModelo(t *testing.T) {
	p := &capture{}
	e := newEnv(t, p, 20)
	resp, err := http.Get(e.server.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != 200 || body["status"] != "ok" || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, body %v", resp.StatusCode, body)
	}
	if len(p.got()) != 0 {
		t.Fatal("/health llamó al modelo")
	}
}

func TestRutaDesconocidaEs404ConFormato(t *testing.T) {
	e := newEnv(t, &capture{}, 20)
	for _, path := range []string{"/nada", "/v1/rating-inference"} { // el GET no existe
		resp, err := http.Get(e.server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&payload)
		resp.Body.Close()
		if code, _ := errorField(t, payload); resp.StatusCode != 404 || code != "not_found" {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, payload)
		}
	}
}

func TestI1_RespuestaCompletaEnOrden(t *testing.T) {
	e := newEnv(t, &capture{}, 20)
	resp, payload := e.post(t, requestBody(12, "Buena"))
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %v", resp.StatusCode, payload)
	}
	items := payload["items"].([]any)
	if len(items) != 12 {
		t.Fatalf("%d ítems", len(items))
	}
	for i, raw := range items {
		item := raw.(map[string]any)
		if item["id"] != fmt.Sprintf("r%d", i) || item["error"] != nil {
			t.Fatalf("posición %d: %v", i, item)
		}
		if rating := int(item["rating"].(float64)); rating != provider.FakeRating(item["id"].(string)) {
			t.Fatalf("posición %d: rating %d", i, rating)
		}
	}
}

func TestItemInvalidoTieneLosCuatroCampos(t *testing.T) {
	e := newEnv(t, &capture{err: fmt.Errorf("%w: no es JSON", provider.ErrUnreadable)}, 20)
	resp, payload := e.post(t, requestBody(2, "Buena"))
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	item := payload["items"].([]any)[0].(map[string]any)
	for _, key := range []string{"id", "rating", "justification", "error"} {
		if _, ok := item[key]; !ok {
			t.Fatalf("falta %s: %v", key, item)
		}
	}
	if item["rating"] != nil || item["justification"] != nil || item["error"] != "invalid_output" {
		t.Fatalf("got %v", item)
	}
}

func TestI12_PedidoInvalido(t *testing.T) {
	cases := []struct {
		name, body, field string
	}{
		{"no es JSON", `{"items": [`, "body"},
		{"no es objeto", `[1, 2]`, "body"},
		{"null", `null`, "body"},
		{"datos de más después del JSON", `{"items": []} {}`, "body"},
		{"sin items", `{"otra": 1}`, "items"},
		{"items null", `{"items": null}`, "items"},
		{"items no es lista", `{"items": {"id": "a"}}`, "items"},
		{"items vacía", `{"items": []}`, "items"},
		{"más que LLM_BATCH_SIZE", requestBody(21, "Buena"), "items"},
		{"ítem que no es objeto", `{"items": ["hola"]}`, "items[0]"},
		{"sin id", `{"items": [{"text": "Buena"}]}`, "items[0].id"},
		{"id vacío", `{"items": [{"id": "  ", "text": "Buena"}]}`, "items[0].id"},
		{"id numérico", `{"items": [{"id": 3, "text": "Buena"}]}`, "items[0].id"},
		{"sin text", `{"items": [{"id": "a"}]}`, "items[0].text"},
		{"text vacío", `{"items": [{"id": "a", "text": ""}]}`, "items[0].text"},
		{"text solo espacios", `{"items": [{"id": "a", "text": " \n\t "}]}`, "items[0].text"},
		{"text no es string", `{"items": [{"id": "a", "text": 5}]}`, "items[0].text"},
		{"id repetido", `{"items": [{"id": "a", "text": "x"}, {"id": "b", "text": "y"}, {"id": "a", "text": "z"}]}`, "items[2].id"},
	}
	p := &capture{}
	e := newEnv(t, p, 20)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := e.post(t, tc.body)
			code, field := errorField(t, payload)
			if resp.StatusCode != 400 || code != "invalid_request" || field != tc.field {
				t.Fatalf("status %d, code %s, field %q (want %q)", resp.StatusCode, code, field, tc.field)
			}
		})
	}
	if len(p.got()) != 0 {
		t.Fatal("un pedido inválido llegó al modelo")
	}
}

func TestCuerpoDemasiadoGrande(t *testing.T) {
	e := newEnv(t, &capture{}, 20)
	resp, payload := e.post(t, requestBody(1, strings.Repeat("a", maxBodyBytes)))
	if code, field := errorField(t, payload); resp.StatusCode != 400 || code != "invalid_request" || field != "body" {
		t.Fatalf("status %d, %v", resp.StatusCode, payload)
	}
}

func TestCamposDeMasSeIgnoran(t *testing.T) {
	e := newEnv(t, &capture{}, 20)
	resp, payload := e.post(t, `{"items": [{"id": "a", "text": "x", "rating": 3}], "extra": true}`)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %v", resp.StatusCode, payload)
	}
}

func TestI13_TextoLargoSeRecortaA2000(t *testing.T) {
	p := &capture{}
	e := newEnv(t, p, 20)
	resp, _ := e.post(t, requestBody(1, strings.Repeat("é", 5000)))
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if n := utf8.RuneCountInString(p.got()[0].Text); n != MaxTextRunes {
		t.Fatalf("el modelo recibió %d runas, want %d", n, MaxTextRunes)
	}
}

func TestI14_LimiteDelLoteConfigurable(t *testing.T) {
	e := newEnv(t, &capture{}, 5)
	if resp, _ := e.post(t, requestBody(5, "x")); resp.StatusCode != 200 {
		t.Fatalf("5 ítems: status %d", resp.StatusCode)
	}
	if resp, _ := e.post(t, requestBody(6, "x")); resp.StatusCode != 400 {
		t.Fatalf("6 ítems: status %d", resp.StatusCode)
	}
}

func TestNoDisponibleEs503ConRetryAfter(t *testing.T) {
	e := newEnv(t, &capture{err: fmt.Errorf("%w: timeout", provider.ErrUnavailable)}, 20)
	resp, payload := e.post(t, requestBody(3, "x"))
	if code, _ := errorField(t, payload); resp.StatusCode != 503 || code != "dependency_unavailable" {
		t.Fatalf("status %d, %v", resp.StatusCode, payload)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("503 sin Retry-After")
	}
	if !strings.Contains(e.logs.String(), `"level":"warn"`) {
		t.Fatalf("503 sin log warn: %s", e.logs.String())
	}
}

func TestI11_ErrorDeConfiguracionEs500(t *testing.T) {
	e := newEnv(t, &capture{err: fmt.Errorf("%w: status 404", provider.ErrConfig)}, 20)
	resp, payload := e.post(t, requestBody(1, "x"))
	if code, _ := errorField(t, payload); resp.StatusCode != 500 || code != "internal_error" {
		t.Fatalf("status %d, %v", resp.StatusCode, payload)
	}
	if !strings.Contains(e.logs.String(), `"level":"error"`) {
		t.Fatalf("500 sin log error: %s", e.logs.String())
	}
}

func TestPanicEs500(t *testing.T) {
	e := newEnv(t, &capture{panics: true}, 20)
	resp, payload := e.post(t, requestBody(1, "x"))
	if code, _ := errorField(t, payload); resp.StatusCode != 500 || code != "internal_error" {
		t.Fatalf("status %d, %v", resp.StatusCode, payload)
	}
}

func TestS3_OllamaCaido(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	logs := &syncWriter{}
	logger := logging.NewWithLevel(logs, slog.LevelInfo)
	openAI := provider.NewOpenAI("http://"+addr+"/v1", "m", 2)
	sem := concurrency.NewSemaphore(2)
	service := inference.NewWithSemaphore(openAI, 5, sem, 2*time.Second, logger)
	transService := translation.New(openAI, sem, 2*time.Second, logger)
	server := httptest.NewServer(NewRouter(service, transService, 20, logger))
	t.Cleanup(server.Close)
	e := env{server: server, logs: logs}

	health, err := http.Get(e.server.URL + "/health")
	if err != nil || health.StatusCode != 200 {
		t.Fatalf("/health: %v %v", health, err)
	}
	health.Body.Close()
	resp, payload := e.post(t, requestBody(3, "x"))
	if code, _ := errorField(t, payload); resp.StatusCode != 503 || code != "dependency_unavailable" {
		t.Fatalf("status %d, %v", resp.StatusCode, payload)
	}
}

// inferFunc es un proveedor de test armado con una función.
type inferFunc func(context.Context, []provider.Item) ([]provider.Output, error)

func (f inferFunc) Infer(ctx context.Context, items []provider.Item) ([]provider.Output, error) {
	return f(ctx, items)
}

// newRemoteEnv arma el router con un modelo remoto y uno local de test.
func newRemoteEnv(t *testing.T, local, remote provider.Provider) env {
	t.Helper()
	logs := &syncWriter{}
	logger := logging.NewWithLevel(logs, slog.LevelInfo)
	sem := concurrency.NewSemaphore(2)
	service := inference.NewWithSemaphore(local, 5, sem, 2*time.Second, logger)
	service.EnableRemote(remote, 2*time.Second, 500, 60000)
	transService := translation.New(&capture{}, sem, 2*time.Second, logger)
	server := httptest.NewServer(NewRouter(service, transService, 20, logger))
	t.Cleanup(server.Close)
	return env{server: server, logs: logs}
}

// remoteWithInvalidR1 es un remoto que resuelve todo menos r1 (nota fuera de rango).
var remoteWithInvalidR1 = inferFunc(func(ctx context.Context, items []provider.Item) ([]provider.Output, error) {
	outs, err := provider.Fake{}.Infer(ctx, items)
	if err == nil {
		outs[1].Rating = json.RawMessage("7")
	}
	return outs, err
})

func TestRemotoConItemsInvalidos_SinModeloLocalEs503(t *testing.T) {
	local := inferFunc(func(context.Context, []provider.Item) ([]provider.Output, error) {
		return nil, fmt.Errorf("%w: conexión rechazada", provider.ErrUnavailable)
	})
	e := newRemoteEnv(t, local, remoteWithInvalidR1)
	resp, payload := e.post(t, requestBody(3, "x"))
	if code, _ := errorField(t, payload); resp.StatusCode != 503 || code != "dependency_unavailable" {
		t.Fatalf("status %d, %v", resp.StatusCode, payload)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("503 sin Retry-After")
	}
	if _, ok := payload["items"]; ok {
		t.Fatalf("un 503 no trae ítems: %v", payload)
	}
	logs := e.logs.String()
	for _, want := range []string{`"level":"warn"`, `"remote_calls":1`, `"local_items":1`} {
		if !strings.Contains(logs, want) {
			t.Fatalf("log del 503 sin %s: %s", want, logs)
		}
	}
}

func TestRemotoConItemsInvalidos_QueElLocalNoResuelveSon200ConInvalidOutput(t *testing.T) {
	local := inferFunc(func(context.Context, []provider.Item) ([]provider.Output, error) {
		return nil, fmt.Errorf("%w: no es JSON", provider.ErrUnreadable)
	})
	e := newRemoteEnv(t, local, remoteWithInvalidR1)
	resp, payload := e.post(t, requestBody(3, "x"))
	if resp.StatusCode != 200 {
		t.Fatalf("status %d, %v", resp.StatusCode, payload)
	}
	items, _ := payload["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("items %v", payload)
	}
	for i, raw := range items {
		item := raw.(map[string]any)
		if item["id"] != fmt.Sprintf("r%d", i) {
			t.Fatalf("posición %d: %v", i, item)
		}
		if i == 1 {
			if item["error"] != "invalid_output" || item["rating"] != nil || item["justification"] != nil {
				t.Fatalf("r1 debería ser invalid_output: %v", item)
			}
		} else if item["error"] != nil || item["rating"] == nil {
			t.Fatalf("posición %d debería ser válida: %v", i, item)
		}
	}
}

func TestLogsPorPedidoSinTextos(t *testing.T) {
	const secret = "TEXTO-SECRETO-DE-LA-RESEÑA"
	e := newEnv(t, &capture{}, 20)
	e.post(t, requestBody(7, secret))
	e.post(t, requestBody(30, secret)) // inválido
	unreadable := newEnv(t, &capture{err: fmt.Errorf("%w", provider.ErrUnreadable)}, 20)
	unreadable.post(t, requestBody(2, secret))

	all := e.logs.String() + unreadable.logs.String()
	if strings.Contains(all, secret) {
		t.Fatalf("los logs incluyen el texto: %s", all)
	}
	var entry map[string]any
	line := strings.SplitN(strings.TrimSpace(e.logs.String()), "\n", 2)[0]
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ts", "level", "service", "msg", "items", "calls", "invalid", "truncated", "duration_ms"} {
		if _, ok := entry[key]; !ok {
			t.Fatalf("log por pedido sin %s: %v", key, entry)
		}
	}
	if entry["items"].(float64) != 7 || entry["calls"].(float64) != 2 {
		t.Fatalf("log %v", entry)
	}
	if !strings.Contains(unreadable.logs.String(), "ilegible") {
		t.Fatalf("respuesta ilegible sin warn: %s", unreadable.logs.String())
	}
}

func (e env) postTranslate(t *testing.T, body string) (*http.Response, map[string]any) {
	t.Helper()
	resp, err := http.Post(e.server.URL+"/v1/translate", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("respuesta que no es JSON: %v", err)
	}
	return resp, payload
}

func TestTranslateEndpointExitoYOrden(t *testing.T) {
	p := &capture{}
	e := newEnv(t, p, 20)
	resp, payload := e.postTranslate(t, `{
		"target_lang": "es",
		"items": [
			{"id": "p1", "text": "Hello world", "preserve_terms": ["Matrix", "  Keanu Reeves  ", " "]},
			{"id": "p2", "text": "Good movie"}
		]
	}`)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %v", resp.StatusCode, payload)
	}
	items := payload["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items=%v", items)
	}
	first := items[0].(map[string]any)
	if first["id"] != "p1" || first["text"] != "[es] Hello world" || first["error"] != nil {
		t.Fatalf("first=%v", first)
	}
	got := p.gotTranslated()
	if len(got) != 2 {
		t.Fatalf("captured=%v", got)
	}
}

func TestTranslateEndpointValidaciones400(t *testing.T) {
	tooManyTerms := make([]string, 21)
	for i := range tooManyTerms {
		tooManyTerms[i] = fmt.Sprintf("t%d", i)
	}
	tooManyTermsJSON, _ := json.Marshal(tooManyTerms)

	cases := []struct {
		name, body, field string
	}{
		{"target_lang faltante", `{"items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"target_lang en rechazado", `{"target_lang":"en","items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"target_lang pt rechazado", `{"target_lang":"pt","items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"target_lang fr rechazado", `{"target_lang":"fr","items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"target_lang it rechazado", `{"target_lang":"it","items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"target_lang de no soportado", `{"target_lang":"de","items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"target_lang desconocido", `{"target_lang":"jp","items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"target_lang ES mayusculas", `{"target_lang":"ES","items":[{"id":"a","text":"hi"}]}`, "target_lang"},
		{"items vacio", `{"target_lang":"es","items":[]}`, "items"},
		{"items supera batch", fmt.Sprintf(`{"target_lang":"es","items":%s}`, func() string {
			arr := make([]map[string]string, 6)
			for i := range arr {
				arr[i] = map[string]string{"id": fmt.Sprintf("x%d", i), "text": "hi"}
			}
			b, _ := json.Marshal(arr)
			return string(b)
		}()), "items"},
		{"id duplicado", `{"target_lang":"es","items":[{"id":"a","text":"x"},{"id":"a","text":"y"}]}`, "items[1].id"},
		{"text vacio", `{"target_lang":"es","items":[{"id":"a","text":"   "}]}`, "items[0].text"},
		{"preserve_terms no lista", `{"target_lang":"es","items":[{"id":"a","text":"hi","preserve_terms":"Matrix"}]}`, "items[0].preserve_terms"},
		{"preserve_terms > 20", fmt.Sprintf(`{"target_lang":"es","items":[{"id":"a","text":"hi","preserve_terms":%s}]}`, string(tooManyTermsJSON)), "items[0].preserve_terms"},
	}

	p := &capture{}
	e := newEnv(t, p, 5)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := e.postTranslate(t, tc.body)
			code, field := errorField(t, payload)
			if resp.StatusCode != 400 || code != "invalid_request" || field != tc.field {
				t.Fatalf("status=%d code=%s field=%q (want %q)", resp.StatusCode, code, field, tc.field)
			}
		})
	}
	if len(p.gotTranslated()) != 0 {
		t.Fatal("pedido inválido alcanzó al proveedor")
	}
}

func TestTranslateRecortaA4000Runas(t *testing.T) {
	p := &capture{}
	e := newEnv(t, p, 20)
	body, _ := json.Marshal(map[string]any{
		"target_lang": "es",
		"items":       []map[string]string{{"id": "1", "text": strings.Repeat("á", 5000)}},
	})
	resp, _ := e.postTranslate(t, string(body))
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if n := utf8.RuneCountInString(p.gotTranslated()[0].Text); n != MaxTranslateTextRunes {
		t.Fatalf("runes=%d, want %d", n, MaxTranslateTextRunes)
	}
}

func TestTranslateErrores503_500_YLogsSinTextoCrudo(t *testing.T) {
	const secret = "SECRETO-SINOPSIS-CONFIDENCIAL"
	e := newEnv(t, &capture{}, 20)
	body, _ := json.Marshal(map[string]any{
		"target_lang": "es",
		"items":       []map[string]string{{"id": "1", "text": secret}},
	})
	resp, _ := e.postTranslate(t, string(body))
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Fatalf("los logs filtraron el texto: %s", e.logs.String())
	}

	e503 := newEnv(t, &capture{translateErr: fmt.Errorf("%w: ollama down", provider.ErrUnavailable)}, 20)
	r503, p503 := e503.postTranslate(t, `{"target_lang":"es","items":[{"id":"1","text":"hi"}]}`)
	if code, _ := errorField(t, p503); r503.StatusCode != 503 || code != "dependency_unavailable" || r503.Header.Get("Retry-After") == "" {
		t.Fatalf("status=%d header=%q payload=%v", r503.StatusCode, r503.Header.Get("Retry-After"), p503)
	}

	e500 := newEnv(t, &capture{translateErr: fmt.Errorf("%w: bad model", provider.ErrConfig)}, 20)
	r500, p500 := e500.postTranslate(t, `{"target_lang":"es","items":[{"id":"1","text":"hi"}]}`)
	if code, _ := errorField(t, p500); r500.StatusCode != 500 || code != "internal_error" {
		t.Fatalf("status=%d payload=%v", r500.StatusCode, p500)
	}
}

func (e env) postChat(t *testing.T, body string) (*http.Response, map[string]any) {
	t.Helper()
	resp, err := http.Post(e.server.URL+"/v1/chat", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST /v1/chat: %v", err)
	}
	defer resp.Body.Close()
	var payload map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	return resp, payload
}

func TestChatValidacion400YRespuestas(t *testing.T) {
	p := &capture{}
	e := newEnv(t, p, 20)
	for _, tc := range []struct {
		name  string
		body  string
		field string
	}{
		{"json invalido", "{", "body"},
		{"sin messages", `{"system":"s"}`, "messages"},
		{"messages vacio", `{"messages":[]}`, "messages"},
		{"rol invalido", `{"messages":[{"role":"system","content":"hi"}]}`, "messages[0].role"},
		{"content vacio", `{"messages":[{"role":"user","content":"  "}]}`, "messages[0].content"},
		{"max_tokens fuera de rango", `{"messages":[{"role":"user","content":"hi"}],"max_tokens":5000}`, "max_tokens"},
		{"json_schema no objeto", `{"messages":[{"role":"user","content":"hi"}],"json_schema":"bad"}`, "json_schema"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := e.postChat(t, tc.body)
			code, field := errorField(t, payload)
			if resp.StatusCode != 400 || code != "invalid_request" || field != tc.field {
				t.Fatalf("status=%d code=%s field=%q (want %q)", resp.StatusCode, code, field, tc.field)
			}
		})
	}

	resp, payload := e.postChat(t, `{"system":"sos cinefilo","messages":[{"role":"user","content":"hola"}]}`)
	if resp.StatusCode != 200 || payload["provider"] != "fake" || payload["model"] != "fake" || payload["content"] == "" {
		t.Fatalf("status=%d payload=%v", resp.StatusCode, payload)
	}
}

func TestChatFallbackGeminiAOllamaY503(t *testing.T) {
	logs := &syncWriter{}
	logger := logging.NewWithLevel(logs, slog.LevelInfo)
	sem := concurrency.NewSemaphore(1)
	local := &capture{}
	remote := &capture{chatErr: &provider.QuotaError{RetryAfter: 10 * time.Second}}
	gate := remotegate.New(100, 600, logger)

	chatSvc := chat.New(local, "qwen2.5:0.5b", sem, time.Second, false, logger)
	chatSvc.EnableRemote(remote, "gemini-3.5-flash-lite", time.Second, gate)
	srv := httptest.NewServer(NewRouterWithChat(
		inference.NewWithSemaphore(local, 5, sem, time.Second, logger),
		translation.New(local, sem, time.Second, logger),
		chatSvc,
		20,
		logger,
	))
	t.Cleanup(srv.Close)

	e := env{server: srv, logs: logs}
	resp, payload := e.postChat(t, `{"messages":[{"role":"user","content":"hola"}]}`)
	if resp.StatusCode != 200 || payload["provider"] != "local" || payload["model"] != "qwen2.5:0.5b" {
		t.Fatalf("expected fallback to local, got status=%d payload=%v", resp.StatusCode, payload)
	}

	e503 := newEnv(t, &capture{chatErr: fmt.Errorf("%w: ollama caido", provider.ErrUnavailable)}, 20)
	r503, p503 := e503.postChat(t, `{"messages":[{"role":"user","content":"hola"}]}`)
	if code, _ := errorField(t, p503); r503.StatusCode != 503 || code != "dependency_unavailable" || r503.Header.Get("Retry-After") == "" {
		t.Fatalf("status=%d header=%q payload=%v", r503.StatusCode, r503.Header.Get("Retry-After"), p503)
	}

	eUnreadable := newEnv(t, &capture{chatErr: fmt.Errorf("%w: json roto", provider.ErrUnreadable)}, 20)
	rUnr, pUnr := eUnreadable.postChat(t, `{"messages":[{"role":"user","content":"hola"}]}`)
	if code, _ := errorField(t, pUnr); rUnr.StatusCode != 503 || code != "dependency_unavailable" || rUnr.Header.Get("Retry-After") == "" {
		t.Fatalf("unreadable should map to 503: status=%d header=%q payload=%v", rUnr.StatusCode, rUnr.Header.Get("Retry-After"), pUnr)
	}
}
