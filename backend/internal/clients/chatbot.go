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

// ChatMessage represents a single turn forwarded to chatbot POST /v1/chat.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatbotRequest is the payload sent to the internal chatbot service.
type ChatbotRequest struct {
	Message string        `json:"message"`
	History []ChatMessage `json:"history,omitempty"`
	UserID  string        `json:"user_id,omitempty"`
	Lang    string        `json:"lang"`
}

// ChatbotResponse is the grounded reply and movie cards returned by chatbot.
type ChatbotResponse struct {
	Reply  string         `json:"reply"`
	Movies []MovieSummary `json:"movies"`
}

// ChatbotClient abstracts HTTP calls to the chatbot microservice.
type ChatbotClient interface {
	Chat(ctx context.Context, req ChatbotRequest) (ChatbotResponse, error)
}

// HTTPChatbotClient calls chatbot over HTTP with a bounded per-request timeout.
type HTTPChatbotClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPChatbotClient creates a chatbot HTTP client.
func NewHTTPChatbotClient(baseURL string, timeout time.Duration) *HTTPChatbotClient {
	return &HTTPChatbotClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (client *HTTPChatbotClient) Chat(ctx context.Context, chatReq ChatbotRequest) (ChatbotResponse, error) {
	payload, err := json.Marshal(chatReq)
	if err != nil {
		return ChatbotResponse{}, fmt.Errorf("%w: marshal chatbot request: %v", ErrDependencyUnavailable, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, client.baseURL+"/v1/chat", bytes.NewReader(payload))
	if err != nil {
		return ChatbotResponse{}, fmt.Errorf("%w: build chatbot request: %v", ErrDependencyUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.httpClient.Do(req)
	if err != nil {
		return ChatbotResponse{}, fmt.Errorf("%w: request chatbot: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return ChatbotResponse{}, fmt.Errorf("%w: read chatbot response: %v", ErrDependencyUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		return ChatbotResponse{}, fmt.Errorf("%w: unexpected chatbot status %d", ErrDependencyUnavailable, resp.StatusCode)
	}

	var out ChatbotResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return ChatbotResponse{}, fmt.Errorf("%w: decode chatbot response: %v", ErrDependencyUnavailable, err)
	}
	if out.Movies == nil {
		out.Movies = []MovieSummary{}
	}
	return out, nil
}
