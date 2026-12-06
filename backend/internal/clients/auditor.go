package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AuditorClient abstracts HTTP calls to auditor.
type AuditorClient interface {
	GetSummary(ctx context.Context) (json.RawMessage, error)
	GetRecords(ctx context.Context, query url.Values) (json.RawMessage, error)
}

// HTTPAuditorClient calls auditor over HTTP with a bounded per-request timeout.
type HTTPAuditorClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPAuditorClient creates an auditor HTTP client.
func NewHTTPAuditorClient(baseURL string, timeout time.Duration) *HTTPAuditorClient {
	return &HTTPAuditorClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (client *HTTPAuditorClient) GetSummary(ctx context.Context) (json.RawMessage, error) {
	return client.getRawJSON(ctx, client.baseURL+"/v1/summary")
}

func (client *HTTPAuditorClient) GetRecords(ctx context.Context, query url.Values) (json.RawMessage, error) {
	endpoint := client.baseURL + "/v1/records"
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return client.getRawJSON(ctx, endpoint)
}

func (client *HTTPAuditorClient) getRawJSON(ctx context.Context, endpoint string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrDependencyUnavailable, err)
	}
	resp, err := client.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request auditor: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()
	return mapRawJSONResponse(resp)
}
