package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Tokens de salida que se le permiten a Gemini por reseña, más un margen. Es holgado a
// propósito: si el modelo gasta tokens en pensar, cuentan contra este límite, y cortar
// la respuesta a la mitad la vuelve ilegible. En Chat aplicamos un piso mínimo equivalente
// para que Gemini 3.x tenga presupuesto para pensar + emitir el JSON completo sin MAX_TOKENS.
const (
	geminiTokensPerItem = 256
	geminiTokensBase    = 512
	minGeminiChatTokens = 1024
)

// QuotaError es un 429 de Gemini (cuota agotada). Envuelve ErrUnavailable: para el
// llamador es un modelo que no está disponible, pero con datos para decidir cuánto
// esperar antes de volver a intentar.
type QuotaError struct {
	// Daily es true si se agotó la cuota diaria (el reinicio es a medianoche del
	// Pacífico) y false si fue la de pedidos por minuto.
	Daily bool
	// RetryAfter es la espera que indicó Google; cero si no la indicó.
	RetryAfter time.Duration
	// Detail es un extracto del cuerpo, para el log.
	Detail string
}

func (e *QuotaError) Error() string {
	kind := "por minuto"
	if e.Daily {
		kind = "diaria"
	}
	return fmt.Sprintf("%s: cuota %s agotada (retry_after=%s): %s", ErrUnavailable, kind, e.RetryAfter, e.Detail)
}

// Unwrap hace que errors.Is(err, ErrUnavailable) sea true.
func (e *QuotaError) Unwrap() error { return ErrUnavailable }

// Gemini habla con la API generateContent de Google (Gemini Developer API).
type Gemini struct {
	endpoint string
	apiKey   string
	client   *http.Client
}

// NewGemini arma el proveedor. baseURL es, por ejemplo,
// https://generativelanguage.googleapis.com/v1beta.
func NewGemini(baseURL, model, apiKey string) *Gemini {
	return &Gemini{
		endpoint: strings.TrimRight(baseURL, "/") + "/models/" + url.PathEscape(model) + ":generateContent",
		apiKey:   apiKey,
		// Sin Timeout: cada llamada trae su propio contexto con LLM_REMOTE_TIMEOUT_S.
		client: &http.Client{},
	}
}

type geminiPart struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

// geminiGenerationConfig no lleva temperature: en Gemini 3.x está deprecada y se ignora.
type geminiGenerationConfig struct {
	ResponseMimeType   string          `json:"responseMimeType,omitempty"`
	ResponseJSONSchema json.RawMessage `json:"responseJsonSchema,omitempty"`
	MaxOutputTokens    int             `json:"maxOutputTokens"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent         `json:"systemInstruction,omitempty"`
	Contents          []geminiContent        `json:"contents"`
	GenerationConfig  geminiGenerationConfig `json:"generationConfig"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
}

// Infer hace una llamada a Gemini con todas las reseñas del pedido.
func (g *Gemini) Infer(ctx context.Context, items []Item) ([]Output, error) {
	payload, err := json.Marshal(g.request(items))
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo armar el pedido: %v", ErrConfig, err)
	}
	content, err := g.doGenerateContent(ctx, payload)
	if err != nil {
		return nil, err
	}
	return parseResults(content, len(items))
}

// Chat hace una llamada conversacional a Gemini y devuelve texto o JSON según ResponseSchema.
func (g *Gemini) Chat(ctx context.Context, chatReq ChatRequest) (string, error) {
	maxTokens := chatReq.MaxTokens
	if maxTokens < minGeminiChatTokens {
		maxTokens = minGeminiChatTokens
	}
	contents := make([]geminiContent, 0, len(chatReq.Messages))
	for _, msg := range chatReq.Messages {
		role := "user"
		if msg.Role == "assistant" || msg.Role == "model" {
			role = "model"
		}
		contents = append(contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: msg.Content}},
		})
	}
	genCfg := geminiGenerationConfig{MaxOutputTokens: maxTokens}
	if len(chatReq.ResponseSchema) > 0 {
		genCfg.ResponseMimeType = "application/json"
		genCfg.ResponseJSONSchema = chatReq.ResponseSchema
	}
	payloadReq := geminiRequest{
		Contents:         contents,
		GenerationConfig: genCfg,
	}
	if strings.TrimSpace(chatReq.System) != "" {
		payloadReq.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: chatReq.System}}}
	}
	payload, err := json.Marshal(payloadReq)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo armar el pedido de chat: %v", ErrConfig, err)
	}
	return g.doGenerateContent(ctx, payload)
}

func (g *Gemini) doGenerateContent(ctx context.Context, payload []byte) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrConfig, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.apiKey)

	resp, err := g.client.Do(req)
	if err != nil {
		return "", transportError(ctx, redactKey(err, g.apiKey))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", transportError(ctx, err)
	}

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return "", quotaError(resp, body)
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout:
		return "", fmt.Errorf("%w: status %d: %s", ErrUnavailable, resp.StatusCode, excerpt(body))
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("%w: status %d: %s", ErrConfig, resp.StatusCode, excerpt(body))
	}

	return geminiText(body)
}

func (g *Gemini) request(items []Item) geminiRequest {
	return geminiRequest{
		SystemInstruction: &geminiContent{Parts: []geminiPart{{Text: systemPrompt}}},
		Contents:          []geminiContent{{Role: "user", Parts: []geminiPart{{Text: numberedReviews(items)}}}},
		GenerationConfig: geminiGenerationConfig{
			ResponseMimeType:   "application/json",
			ResponseJSONSchema: Schema(len(items)),
			MaxOutputTokens:    geminiTokensPerItem*len(items) + geminiTokensBase,
		},
	}
}

// geminiText junta el texto de la primera respuesta (sin las partes de pensamiento). Si
// el modelo no terminó normalmente o Google bloqueó el pedido, es ilegible.
func geminiText(body []byte) (string, error) {
	var resp geminiResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("%w: la respuesta no tiene la forma de generateContent", ErrUnreadable)
	}
	if reason := resp.PromptFeedback.BlockReason; reason != "" {
		return "", fmt.Errorf("%w: pedido bloqueado (%s)", ErrUnreadable, reason)
	}
	if len(resp.Candidates) == 0 {
		return "", fmt.Errorf("%w: la respuesta no trae candidatos", ErrUnreadable)
	}
	candidate := resp.Candidates[0]
	if candidate.FinishReason != "" && candidate.FinishReason != "STOP" {
		return "", fmt.Errorf("%w: finishReason %s", ErrUnreadable, candidate.FinishReason)
	}
	var text strings.Builder
	for _, part := range candidate.Content.Parts {
		if !part.Thought {
			text.WriteString(part.Text)
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		return "", fmt.Errorf("%w: la respuesta no trae texto", ErrUnreadable)
	}
	return text.String(), nil
}

// quotaError arma el error de un 429 a partir de error.details: un QuotaFailure cuyo
// quotaId contiene "PerDay" es la cuota diaria, y un RetryInfo trae la espera.
func quotaError(resp *http.Response, body []byte) error {
	var parsed struct {
		Error struct {
			Details []struct {
				Violations []struct {
					QuotaID string `json:"quotaId"`
				} `json:"violations"`
				RetryDelay string `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	quota := &QuotaError{Detail: excerpt(body)}
	if json.Unmarshal(body, &parsed) == nil {
		for _, detail := range parsed.Error.Details {
			for _, violation := range detail.Violations {
				if strings.Contains(violation.QuotaID, "PerDay") {
					quota.Daily = true
				}
			}
			if d, err := time.ParseDuration(detail.RetryDelay); err == nil && d > 0 {
				quota.RetryAfter = d
			}
		}
	}
	if quota.RetryAfter == 0 {
		if secs, err := time.ParseDuration(resp.Header.Get("Retry-After") + "s"); err == nil && secs > 0 {
			quota.RetryAfter = secs
		}
	}
	return quota
}

// redactKey saca la key de un error de red por si net/http la incluyera en el texto.
// La key va en un header, no en la URL, así que no debería aparecer; es una defensa.
func redactKey(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "[redacted]"))
}
