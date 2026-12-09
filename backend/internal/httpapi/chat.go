package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"dcic-flix26/backend/internal/clients"
	"dcic-flix26/backend/internal/users"
)

const (
	maxChatBodyBytes    = 256 << 10
	maxChatMessageRunes = 1000
	maxChatHistoryItems = 20
	maxChatHistoryRunes = 2000
)

type chatRequestPayload struct {
	Message string               `json:"message"`
	History []chatHistoryMessage `json:"history"`
	UserID  string               `json:"user_id"`
}

type chatHistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (apiServer *server) handleChat(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Add("Vary", "Cookie")
	lang := resolveRequestLanguage(request)
	writer.Header().Set("Content-Language", lang)

	if !apiServer.stateTracker.CanChat() {
		writeError(writer, http.StatusServiceUnavailable, ErrCodeNotReady, "chat is not ready yet", map[string]string{
			"state": string(apiServer.stateTracker.Current()),
		})
		return
	}

	reqPayload, validationErr := apiServer.parseAndValidateChat(writer, request, lang)
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	if apiServer.chatbotClient == nil {
		writeError(writer, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, "chatbot temporarily unavailable", nil)
		return
	}

	resp, err := apiServer.chatbotClient.Chat(request.Context(), reqPayload)
	if err != nil {
		apiServer.handleUpstreamError(writer, "chatbot", err)
		return
	}
	if resp.Movies == nil {
		resp.Movies = []clients.MovieSummary{}
	}
	writeJSON(writer, http.StatusOK, resp)
}

func (apiServer *server) parseAndValidateChat(writer http.ResponseWriter, request *http.Request, lang string) (clients.ChatbotRequest, *validationError) {
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, maxChatBodyBytes))
	if err != nil {
		return clients.ChatbotRequest{}, &validationError{field: "body", message: "request body is unreadable or exceeds size limit"}
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return clients.ChatbotRequest{}, &validationError{field: "body", message: "request body must not be empty"}
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()

	var raw chatRequestPayload
	if err := decoder.Decode(&raw); err != nil {
		return clients.ChatbotRequest{}, &validationError{field: "body", message: "invalid JSON payload"}
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return clients.ChatbotRequest{}, &validationError{field: "body", message: "unexpected trailing data after JSON object"}
	}

	message := strings.TrimSpace(raw.Message)
	if message == "" {
		return clients.ChatbotRequest{}, &validationError{field: "message", message: "message must be a non-empty string"}
	}
	if utf8.RuneCountInString(message) > maxChatMessageRunes {
		return clients.ChatbotRequest{}, &validationError{field: "message", message: "message exceeds 1000 characters"}
	}

	if len(raw.History) > maxChatHistoryItems {
		return clients.ChatbotRequest{}, &validationError{field: "history", message: "history accepts at most 20 messages"}
	}
	history := make([]clients.ChatMessage, 0, len(raw.History))
	for _, turn := range raw.History {
		role := strings.TrimSpace(turn.Role)
		if role != "user" && role != "assistant" {
			return clients.ChatbotRequest{}, &validationError{field: "history", message: "history role must be user or assistant"}
		}
		content := strings.TrimSpace(turn.Content)
		if content == "" || utf8.RuneCountInString(content) > maxChatHistoryRunes {
			return clients.ChatbotRequest{}, &validationError{field: "history", message: "history content must be between 1 and 2000 characters"}
		}
		history = append(history, clients.ChatMessage{Role: role, Content: content})
	}

	userID := strings.TrimSpace(raw.UserID)
	if userID != "" {
		if !users.IsValidFormat(userID) || !apiServer.users.Exists(userID) {
			return clients.ChatbotRequest{}, &validationError{field: "user_id", message: "unknown or invalid user_id"}
		}
	}

	return clients.ChatbotRequest{
		Message: message,
		History: history,
		UserID:  userID,
		Lang:    lang,
	}, nil
}
