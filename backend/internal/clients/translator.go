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

// TranslateItem represents a single text entry sent to translator POST /v1/translate.
type TranslateItem struct {
	ID            string   `json:"id"`
	Text          string   `json:"text"`
	PreserveTerms []string `json:"preserve_terms,omitempty"`
}

// TranslateResult represents a translated item returned by translator.
type TranslateResult struct {
	ID     string  `json:"id"`
	Text   *string `json:"text"`
	Cached bool    `json:"cached"`
	Error  *string `json:"error"`
}

// TranslatorClient abstracts HTTP calls to translator.
type TranslatorClient interface {
	Translate(ctx context.Context, targetLang string, items []TranslateItem) ([]TranslateResult, error)
}

// HTTPTranslatorClient calls translator over HTTP with a bounded per-request timeout.
type HTTPTranslatorClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPTranslatorClient creates a translator HTTP client.
func NewHTTPTranslatorClient(baseURL string, timeout time.Duration) *HTTPTranslatorClient {
	return &HTTPTranslatorClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (client *HTTPTranslatorClient) Translate(ctx context.Context, targetLang string, items []TranslateItem) ([]TranslateResult, error) {
	payload, err := json.Marshal(struct {
		TargetLang string          `json:"target_lang"`
		Items      []TranslateItem `json:"items"`
	}{
		TargetLang: targetLang,
		Items:      items,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: marshal translate request: %v", ErrDependencyUnavailable, err)
	}

	endpoint := client.baseURL + "/v1/translate"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrDependencyUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request translator: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read translator response: %v", ErrDependencyUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: unexpected translator status %d", ErrDependencyUnavailable, resp.StatusCode)
	}

	var envelope struct {
		Items []TranslateResult `json:"items"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("%w: decode translator response: %v", ErrDependencyUnavailable, err)
	}
	if len(envelope.Items) != len(items) {
		return nil, fmt.Errorf("%w: translator returned %d items, expected %d", ErrDependencyUnavailable, len(envelope.Items), len(items))
	}
	return envelope.Items, nil
}
