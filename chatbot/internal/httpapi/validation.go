package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"dcic-flix26/chatbot/internal/chat"
	"dcic-flix26/chatbot/internal/clients"
)

const (
	maxBodyBytes          = 256 << 10
	maxMessageRunes       = 1000
	maxHistoryItems       = 20
	maxHistoryContentRune = 2000
)

type validationError struct {
	field   string
	message string
}

type rawChatRequest struct {
	Message string               `json:"message"`
	History []rawHistoryMessage  `json:"history"`
	UserID  string               `json:"user_id"`
	Lang    string               `json:"lang"`
}

type rawHistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func parseChatRequest(writer http.ResponseWriter, request *http.Request) (chat.TurnInput, *validationError) {
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, maxBodyBytes))
	if err != nil {
		return chat.TurnInput{}, &validationError{field: "body", message: "request body is unreadable or exceeds size limit"}
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return chat.TurnInput{}, &validationError{field: "body", message: "request body must not be empty"}
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()

	var payload rawChatRequest
	if err := decoder.Decode(&payload); err != nil {
		return chat.TurnInput{}, &validationError{field: "body", message: "invalid JSON payload"}
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return chat.TurnInput{}, &validationError{field: "body", message: "unexpected trailing data after JSON object"}
	}

	message := strings.TrimSpace(payload.Message)
	if message == "" {
		return chat.TurnInput{}, &validationError{field: "message", message: "message must be a non-empty string"}
	}
	if utf8.RuneCountInString(message) > maxMessageRunes {
		return chat.TurnInput{}, &validationError{field: "message", message: "message exceeds 1000 characters"}
	}

	if len(payload.History) > maxHistoryItems {
		return chat.TurnInput{}, &validationError{field: "history", message: "history accepts at most 20 messages"}
	}
	history := make([]clients.ChatMessage, 0, len(payload.History))
	for _, item := range payload.History {
		role := strings.TrimSpace(item.Role)
		if role != "user" && role != "assistant" {
			return chat.TurnInput{}, &validationError{field: "history", message: "history role must be user or assistant"}
		}
		content := strings.TrimSpace(item.Content)
		if content == "" || utf8.RuneCountInString(content) > maxHistoryContentRune {
			return chat.TurnInput{}, &validationError{field: "history", message: "history content must be between 1 and 2000 characters"}
		}
		history = append(history, clients.ChatMessage{Role: role, Content: content})
	}

	lang := strings.TrimSpace(payload.Lang)
	if lang == "" {
		lang = "es"
	} else if lang != "es" && lang != "en" {
		return chat.TurnInput{}, &validationError{field: "lang", message: "lang must be es or en"}
	}

	return chat.TurnInput{
		Message: message,
		History: history,
		UserID:  strings.TrimSpace(payload.UserID),
		Lang:    lang,
	}, nil
}
