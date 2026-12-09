package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxResponseBytes = 16 << 20

var (
	// ErrUnavailable indica indisponibilidad temporal, timeout o 5xx de llm-adapter.
	ErrUnavailable = errors.New("llm-adapter unavailable")
	// ErrConfig indica un pedido inválido o error permanente de configuración en llm-adapter.
	ErrConfig = errors.New("llm-adapter rejected request or misconfigured")
)

// TranslateItem representa un ítem enviado a POST /v1/translate en llm-adapter.
type TranslateItem struct {
	ID            string   `json:"id"`
	Text          string   `json:"text"`
	PreserveTerms []string `json:"preserve_terms,omitempty"`
}

// TranslateResult representa un ítem devuelto por llm-adapter.
type TranslateResult struct {
	ID    string  `json:"id"`
	Text  *string `json:"text"`
	Error *string `json:"error"`
}

// LLMAdapterClient abstrae la comunicación HTTP con llm-adapter.
type LLMAdapterClient interface {
	Translate(ctx context.Context, targetLang string, items []TranslateItem) ([]TranslateResult, error)
}

// HTTPLLMAdapterClient implementa LLMAdapterClient vía net/http con timeout acotado.
type HTTPLLMAdapterClient struct {
	endpoint   string
	httpClient *http.Client
}

// NewLLMAdapterClient crea un cliente HTTP hacia llm-adapter.
func NewLLMAdapterClient(baseURL string, timeout time.Duration) *HTTPLLMAdapterClient {
	return &HTTPLLMAdapterClient{
		endpoint:   strings.TrimRight(baseURL, "/") + "/v1/translate",
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (c *HTTPLLMAdapterClient) Translate(ctx context.Context, targetLang string, items []TranslateItem) ([]TranslateResult, error) {
	payload, err := json.Marshal(struct {
		TargetLang string          `json:"target_lang"`
		Items      []TranslateItem `json:"items"`
	}{
		TargetLang: targetLang,
		Items:      items,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: marshal translate request: %v", ErrConfig, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrConfig, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request llm-adapter: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: read llm-adapter response: %v", ErrUnavailable, err)
	}

	switch {
	case resp.StatusCode == http.StatusOK:
		var parsed struct {
			Items []TranslateResult `json:"items"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Items) != len(items) {
			return nil, fmt.Errorf("%w: invalid llm-adapter 200 payload", ErrConfig)
		}
		return parsed.Items, nil
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode >= 500:
		if resp.StatusCode == http.StatusInternalServerError && strings.Contains(string(body), `"internal_error"`) {
			return nil, fmt.Errorf("%w: llm-adapter returned 500 internal_error", ErrConfig)
		}
		return nil, fmt.Errorf("%w: llm-adapter status %d", ErrUnavailable, resp.StatusCode)
	default:
		return nil, fmt.Errorf("%w: llm-adapter status %d", ErrConfig, resp.StatusCode)
	}
}
