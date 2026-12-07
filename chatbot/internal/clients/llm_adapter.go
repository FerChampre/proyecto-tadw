package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ChatMessage representa un turno en el historial enviado a llm-adapter POST /v1/chat.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest representa el cuerpo enviado a llm-adapter POST /v1/chat.
type ChatRequest struct {
	System     string          `json:"system,omitempty"`
	Messages   []ChatMessage   `json:"messages"`
	JSONSchema json.RawMessage `json:"json_schema,omitempty"`
	MaxTokens  int             `json:"max_tokens,omitempty"`
}

// ChatResponse representa la respuesta de llm-adapter POST /v1/chat.
type ChatResponse struct {
	Content  string `json:"content"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// LLMAdapterClient abstrae las llamadas de chat al servicio llm-adapter.
type LLMAdapterClient interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// HTTPLLMAdapterClient implementa LLMAdapterClient sobre HTTP.
type HTTPLLMAdapterClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPLLMAdapterClient crea un cliente HTTP para llm-adapter.
func NewHTTPLLMAdapterClient(baseURL string, timeout time.Duration) *HTTPLLMAdapterClient {
	return &HTTPLLMAdapterClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (c *HTTPLLMAdapterClient) Chat(ctx context.Context, chatReq ChatRequest) (ChatResponse, error) {
	payload, err := json.Marshal(chatReq)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("%w: marshal chat request: %v", ErrDependencyUnavailable, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/chat", bytes.NewReader(payload))
	if err != nil {
		return ChatResponse{}, fmt.Errorf("%w: build chat request: %v", ErrDependencyUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("%w: request llm-adapter: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("%w: read llm-adapter response: %v", ErrDependencyUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		return ChatResponse{}, fmt.Errorf("%w: unexpected llm-adapter status %d", ErrDependencyUnavailable, resp.StatusCode)
	}
	var out ChatResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return ChatResponse{}, fmt.Errorf("%w: decode llm-adapter response: %v", ErrDependencyUnavailable, err)
	}
	return out, nil
}
