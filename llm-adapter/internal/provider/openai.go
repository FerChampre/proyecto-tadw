package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Instrucciones para Gemini (rating-inference). La justificación se pide en inglés,
// como todos los textos que se guardan en los datos, aunque el idioma no se valida
// (spec A5). Se pide una sola oración completa, sin comillas y sin copiar la reseña.
const systemPrompt = "You rate movie reviews. For each numbered review, return under its number " +
	"a rating from 1 (very negative) to 5 (very positive) and a short justification " +
	"in English explaining the rating. The justification must be a single complete " +
	"sentence ending in a period, at most 18 words and under 120 characters. " +
	"Never use double quotes and never quote the review: paraphrase it."

// localSystemPrompt son las instrucciones para el modelo local (ollama), que solo
// devuelve la nota. Con qwen2.5:0.5b, la justificación copiaba la reseña en inglés en
// el 75 % de los casos, y generarla era más de la mitad del tiempo de cada llamada
// (INFORME_JUSTIFICACION.md). La justificación la pone el adaptador: LocalJustification.
// La escala se describe completa: con solo los extremos ("1 very negative ... 5 very
// positive"), sacar la justificación bajaba la nota (±1 de 86 % a 79,5 % en la muestra
// rated de cmd/bench); con la escala completa queda en 85 %, con mejor acierto exacto.
const localSystemPrompt = "You rate movie reviews by the opinion of the reviewer. For each numbered " +
	"review, return under its number a rating from 1 to 5: 1 terrible, 2 poor, 3 mixed or average, " +
	"4 good, 5 excellent."

// LocalJustification es la justificación de las reseñas que resuelve el modelo local,
// que no la genera. Cumple el contrato (justificación no vacía, 05 §5), así que el
// sanitizer y el auditor la tratan como cualquier otra.
const LocalJustification = "Rating inferred by local model based on review tone; without justification."

// MaxJustificationChars es el largo máximo de la justificación en el esquema de Gemini.
// Gemini ignora maxLength (el límite real lo pone el prompt), pero la validación lo usa
// para detectar justificaciones cortadas por el tope (inference.trimCappedJustification).
// Queda por debajo de los 300 caracteres de la spec, que igual se validan después
// (spec §4.3).
const MaxJustificationChars = 120

// Tokens que se le permiten al modelo local por reseña, más un margen fijo (plan §4.1).
// Solo genera la nota (`"1":{"rating":4}`, unos 10 tokens con los espacios). El esquema
// ya acota la salida; este límite es la última defensa contra una respuesta que no
// termina.
const (
	maxTokensPerItem = 20
	maxTokensBase    = 40

	minTranslateTokens = 256
	maxTranslateTokens = 1200
)

var translateSchema = json.RawMessage(`{"type":"object","properties":{"translation":{"type":"string","minLength":1}},"required":["translation"],"additionalProperties":false}`)

var targetLanguageNames = map[string]string{
	"es": "Spanish",
}

// maxResponseBytes acota cuánto se lee de una respuesta del modelo.
const maxResponseBytes = 4 << 20

// OpenAI habla con la API de Ollama compatible con OpenAI (plan §4.3).
type OpenAI struct {
	endpoint string
	model    string
	client   *http.Client
}

// NewOpenAI arma el proveedor. maxConns es el máximo de llamadas en curso, para que el
// cliente HTTP reutilice esas conexiones.
func NewOpenAI(baseURL, model string, maxConns int) *OpenAI {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = maxConns
	return &OpenAI{
		endpoint: strings.TrimRight(baseURL, "/") + "/chat/completions",
		model:    model,
		// Sin Timeout: cada llamada trae su propio contexto con LLM_TIMEOUT_S.
		client: &http.Client{Transport: transport},
	}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type jsonSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Infer hace una llamada al modelo con todas las reseñas del grupo. Al modelo local solo
// se le pide la nota: cada reseña que vuelve con nota lleva LocalJustification, y si el
// modelo devolviera otra justificación, se descarta.
func (o *OpenAI) Infer(ctx context.Context, items []Item) ([]Output, error) {
	content, err := o.doChatCompletion(ctx, o.request(items))
	if err != nil {
		return nil, err
	}
	outputs, err := parseResults(content, len(items))
	if err != nil {
		return nil, err
	}
	justification, _ := json.Marshal(LocalJustification)
	for i := range outputs {
		if outputs[i].Rating != nil {
			outputs[i].Justification = justification
		}
	}
	return outputs, nil
}

// Translate traduce un texto individual al idioma destino preservando títulos y nombres propios.
func (o *OpenAI) Translate(ctx context.Context, targetLang string, item TranslationItem) (string, error) {
	langName, ok := targetLanguageNames[targetLang]
	if !ok {
		return "", fmt.Errorf("%w: idioma destino no soportado %q", ErrConfig, targetLang)
	}
	content, err := o.doChatCompletion(ctx, o.translateRequest(langName, item))
	if err != nil {
		return "", err
	}
	return parseTranslationResult(content)
}

// Chat hace una llamada conversacional contra el endpoint compatible con OpenAI (Ollama).
func (o *OpenAI) Chat(ctx context.Context, req ChatRequest) (string, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 512
	}
	msgs := make([]chatMessage, 0, len(req.Messages)+1)
	if strings.TrimSpace(req.System) != "" {
		msgs = append(msgs, chatMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		msgs = append(msgs, chatMessage{Role: m.Role, Content: m.Content})
	}
	var rf *responseFormat
	if len(req.ResponseSchema) > 0 {
		rf = &responseFormat{
			Type:       "json_schema",
			JSONSchema: jsonSchema{Name: "chat_response", Strict: true, Schema: req.ResponseSchema},
		}
	}
	content, err := o.doChatCompletion(ctx, chatRequest{
		Model:          o.model,
		Messages:       msgs,
		Temperature:    0.2,
		MaxTokens:      maxTokens,
		ResponseFormat: rf,
	})
	if err != nil {
		return "", err
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("%w: la respuesta de chat llegó vacía", ErrUnreadable)
	}
	return content, nil
}

func (o *OpenAI) doChatCompletion(ctx context.Context, chatReq chatRequest) (string, error) {
	payload, err := json.Marshal(chatReq)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo armar el pedido: %v", ErrConfig, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrConfig, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(req)
	if err != nil {
		return "", transportError(ctx, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", transportError(ctx, err)
	}

	switch {
	case resp.StatusCode >= 500:
		return "", fmt.Errorf("%w: status %d: %s", ErrUnavailable, resp.StatusCode, excerpt(body))
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("%w: status %d: %s", ErrConfig, resp.StatusCode, excerpt(body))
	}

	var chat chatResponse
	if err := json.Unmarshal(body, &chat); err != nil || len(chat.Choices) == 0 {
		return "", fmt.Errorf("%w: la respuesta no tiene la forma de chat/completions", ErrUnreadable)
	}
	return chat.Choices[0].Message.Content, nil
}

func (o *OpenAI) request(items []Item) chatRequest {
	return chatRequest{
		Model: o.model,
		Messages: []chatMessage{
			{Role: "system", Content: localSystemPrompt},
			{Role: "user", Content: numberedReviews(items)},
		},
		Temperature: 0,
		MaxTokens:   maxTokensPerItem*len(items) + maxTokensBase,
		ResponseFormat: &responseFormat{
			Type:       "json_schema",
			JSONSchema: jsonSchema{Name: "ratings", Strict: true, Schema: RatingSchema(len(items))},
		},
	}
}

// numberedReviews arma el texto del usuario: una reseña numerada por línea. Lo usan
// todos los proveedores de inferencia.
func numberedReviews(items []Item) string {
	var user strings.Builder
	for i, item := range items {
		// Una reseña por línea: los saltos de línea del texto pasan a espacios.
		fmt.Fprintf(&user, "%d. %s\n", i+1, strings.Join(strings.Fields(item.Text), " "))
	}
	return user.String()
}

func (o *OpenAI) translateRequest(langName string, item TranslationItem) chatRequest {
	system := "You translate movie synopses and viewer reviews into " + langName + ". " +
		"Translate accurately preserving tone and meaning. " +
		"Preserve proper nouns, character names, person names, and original movie titles without translating them."
	if presentTerms := filterPresentTerms(item.Text, item.PreserveTerms); len(presentTerms) > 0 {
		system += " Keep these exact terms verbatim without translating: " + strings.Join(presentTerms, ", ") + "."
	}
	system += ` Respond ONLY with a JSON object of the form {"translation": "<translated text>"}. ` +
		`Put ONLY the translated text in "translation", with no preamble, no explanations, no notes, and no extra text.`

	maxTokens := len([]rune(item.Text))/2 + 256
	if maxTokens < minTranslateTokens {
		maxTokens = minTranslateTokens
	} else if maxTokens > maxTranslateTokens {
		maxTokens = maxTranslateTokens
	}

	return chatRequest{
		Model: o.model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: strings.TrimSpace(item.Text)},
		},
		Temperature: 0,
		MaxTokens:   maxTokens,
		ResponseFormat: &responseFormat{
			Type:       "json_schema",
			JSONSchema: jsonSchema{Name: "translation", Strict: true, Schema: translateSchema},
		},
	}
}

func filterPresentTerms(text string, terms []string) []string {
	if len(terms) == 0 {
		return nil
	}
	lowerText := strings.ToLower(text)
	seen := make(map[string]struct{}, len(terms))
	out := make([]string, 0, len(terms))
	for _, raw := range terms {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		lowerTerm := strings.ToLower(clean)
		if _, dup := seen[lowerTerm]; dup {
			continue
		}
		if strings.Contains(lowerText, lowerTerm) {
			seen[lowerTerm] = struct{}{}
			out = append(out, clean)
		}
	}
	return out
}

func parseTranslationResult(content string) (string, error) {
	var parsed struct {
		Translation string `json:"translation"`
	}
	if err := json.Unmarshal([]byte(stripFences(content)), &parsed); err != nil {
		return "", fmt.Errorf("%w: la respuesta de traducción no es JSON válido", ErrUnreadable)
	}
	text := strings.TrimSpace(parsed.Translation)
	if text == "" {
		return "", fmt.Errorf("%w: la traducción devuelta está vacía", ErrUnreadable)
	}
	return text, nil
}

// Schema es el esquema de la respuesta de Gemini para un grupo de k reseñas: un objeto
// con una clave por reseña ("1".."k"), todas obligatorias, y en cada una la nota (1..5)
// y la justificación.
//
// Se arma como texto y no con un map: encoding/json ordena las claves de un map, y el
// modelo genera las propiedades en el orden del esquema. Con la justificación antes
// que la nota (orden alfabético), los modelos chicos se confunden (plan §4.3).
func Schema(k int) json.RawMessage {
	return keyedSchema(k, fmt.Sprintf(`{"type":"object","properties":{`+
		`"rating":{"type":"integer","enum":[1,2,3,4,5]},`+
		`"justification":{"type":"string","minLength":1,"maxLength":%d}},`+
		`"required":["rating","justification"],"additionalProperties":false}`, MaxJustificationChars))
}

// RatingSchema es el esquema del modelo local: como Schema, pero cada reseña lleva solo
// la nota. Ollama restringe la generación a él, así que el modelo devuelve cada número
// exactamente una vez y en orden: no puede repetir ni saltear reseñas.
func RatingSchema(k int) json.RawMessage {
	return keyedSchema(k, `{"type":"object","properties":{`+
		`"rating":{"type":"integer","enum":[1,2,3,4,5]}},`+
		`"required":["rating"],"additionalProperties":false}`)
}

// keyedSchema arma un objeto con las claves "1".."k", todas obligatorias y en orden,
// cada una con el esquema item.
func keyedSchema(k int, item string) json.RawMessage {
	properties := make([]string, k)
	required := make([]string, k)
	for i := range k {
		properties[i] = fmt.Sprintf(`"%d":%s`, i+1, item)
		required[i] = fmt.Sprintf(`"%d"`, i+1)
	}
	return json.RawMessage(`{"type":"object","properties":{` + strings.Join(properties, ",") +
		`},"required":[` + strings.Join(required, ",") + `],"additionalProperties":false}`)
}

// parseResults traduce el contenido del modelo a una salida por ítem. El modelo nunca
// ve los ids: cada resultado viene bajo el número de la reseña (plan §4.3).
func parseResults(content string, k int) ([]Output, error) {
	var byNumber map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stripFences(content)), &byNumber); err != nil || byNumber == nil {
		return nil, fmt.Errorf("%w: el contenido no es un objeto JSON", ErrUnreadable)
	}
	outputs := make([]Output, k)
	found := 0
	for i := range outputs {
		raw, ok := byNumber[strconv.Itoa(i+1)]
		if !ok {
			continue // falta: ese ítem vuelve inválido (I4)
		}
		found++
		var entry struct {
			Rating        json.RawMessage `json:"rating"`
			Justification json.RawMessage `json:"justification"`
		}
		if json.Unmarshal(raw, &entry) == nil {
			outputs[i] = Output{Rating: entry.Rating, Justification: entry.Justification}
		}
	}
	if found == 0 {
		return nil, fmt.Errorf("%w: el contenido no tiene ninguna de las reseñas pedidas", ErrUnreadable)
	}
	return outputs, nil // las claves que no se pidieron se ignoran (I5)
}

// stripFences tolera un bloque ```json ... ``` alrededor del JSON.
func stripFences(content string) string {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimPrefix(trimmed, "json")
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(trimmed), "```"))
}

// transportError clasifica un error de red: el timeout de la llamada y la conexión
// rechazada son ErrUnavailable; si el pedido se canceló desde afuera, devuelve eso.
func transportError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			return fmt.Errorf("%w: sin respuesta dentro del timeout", ErrUnavailable)
		}
		return ctxErr
	}
	return fmt.Errorf("%w: %v", ErrUnavailable, err)
}

func excerpt(body []byte) string {
	const limit = 200
	text := strings.TrimSpace(string(body))
	if len(text) > limit {
		return text[:limit] + "…"
	}
	return text
}
