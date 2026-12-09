package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"dcic-flix26/llm-adapter/internal/provider"
)

// MaxTextRunes es el largo máximo del texto que va al modelo en rating-inference: el
// máximo de una reseña nueva (spec §4.1, RF-BE-04). Lo que pase se recorta.
const MaxTextRunes = 2000

// MaxTranslateTextRunes es el largo máximo del texto enviado al modelo para traducción.
const MaxTranslateTextRunes = 4000

// MaxPreserveTerms acota cuántos términos protegidos admite cada ítem de traducción.
const MaxPreserveTerms = 20

// maxBodyBytes acota el cuerpo del pedido: 20 reseñas/sinopsis entran cómodamente en 1 MiB.
const maxBodyBytes = 1 << 20

var translatableLanguages = map[string]struct{}{
	"es": {},
}

// requestError es un pedido inválido: 400 con el campo que falló (03 §4.1).
type requestError struct {
	field   string
	message string
}

func (e *requestError) Error() string { return e.field + ": " + e.message }

func invalidField(field, format string, args ...any) *requestError {
	return &requestError{field: field, message: fmt.Sprintf(format, args...)}
}

// parseRequest lee y valida el cuerpo de POST /v1/rating-inference (spec §4.1). Los
// campos que no están en el contrato se ignoran.
func parseRequest(w http.ResponseWriter, r *http.Request, batchSize int) ([]provider.Item, *requestError) {
	_, items, reqErr := parseEnvelopeAndItems(w, r, batchSize, MaxTextRunes, false)
	if reqErr != nil {
		return nil, reqErr
	}
	out := make([]provider.Item, len(items))
	for i, it := range items {
		out[i] = provider.Item{ID: it.ID, Text: it.Text}
	}
	return out, nil
}

// parseTranslateRequest lee y valida el cuerpo de POST /v1/translate.
func parseTranslateRequest(w http.ResponseWriter, r *http.Request, batchSize int) (string, []provider.TranslationItem, *requestError) {
	envelope, items, reqErr := parseEnvelopeAndItems(w, r, batchSize, MaxTranslateTextRunes, true)
	if reqErr != nil {
		return "", nil, reqErr
	}
	targetLang, ok := nonEmptyString(envelope["target_lang"])
	if !ok {
		return "", nil, invalidField("target_lang", "debe ser es")
	}
	if _, supported := translatableLanguages[targetLang]; !supported {
		return "", nil, invalidField("target_lang", "idioma %q no soportado (se espera es)", targetLang)
	}
	return targetLang, items, nil
}

const (
	maxChatMessages    = 20
	maxChatMessageRune = 4000
	maxChatTokens      = 4096
	defaultChatTokens  = 512
)

// parseChatRequest lee y valida el cuerpo de POST /v1/chat.
func parseChatRequest(w http.ResponseWriter, r *http.Request) (provider.ChatRequest, *requestError) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return provider.ChatRequest{}, invalidField("body", "no se pudo leer o pasa de %d bytes", maxBodyBytes)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil || envelope == nil {
		return provider.ChatRequest{}, invalidField("body", "debe ser un objeto JSON")
	}

	var system string
	if rawSys, ok := envelope["system"]; ok && string(rawSys) != "null" {
		if json.Unmarshal(rawSys, &system) != nil {
			return provider.ChatRequest{}, invalidField("system", "debe ser un string")
		}
		system = truncateRunes(strings.TrimSpace(system), maxChatMessageRune)
	}

	var rawMsgs []json.RawMessage
	if raw, ok := envelope["messages"]; !ok || json.Unmarshal(raw, &rawMsgs) != nil || rawMsgs == nil {
		return provider.ChatRequest{}, invalidField("messages", "debe ser una lista")
	}
	if len(rawMsgs) == 0 {
		return provider.ChatRequest{}, invalidField("messages", "no puede estar vacía")
	}
	if len(rawMsgs) > maxChatMessages {
		return provider.ChatRequest{}, invalidField("messages", "admite como máximo %d mensajes", maxChatMessages)
	}

	msgs := make([]provider.ChatMessage, len(rawMsgs))
	for i, raw := range rawMsgs {
		field := fmt.Sprintf("messages[%d]", i)
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return provider.ChatRequest{}, invalidField(field, "debe ser un objeto")
		}
		role, ok := nonEmptyString(fields["role"])
		if !ok || (role != "user" && role != "assistant") {
			return provider.ChatRequest{}, invalidField(field+".role", "debe ser user o assistant")
		}
		content, ok := nonEmptyString(fields["content"])
		if !ok {
			return provider.ChatRequest{}, invalidField(field+".content", "debe ser un string con contenido")
		}
		msgs[i] = provider.ChatMessage{
			Role:    role,
			Content: truncateRunes(strings.TrimSpace(content), maxChatMessageRune),
		}
	}

	var responseSchema json.RawMessage
	if rawSchema, ok := envelope["json_schema"]; ok && len(rawSchema) > 0 && string(rawSchema) != "null" {
		var schemaObj map[string]any
		if json.Unmarshal(rawSchema, &schemaObj) != nil || schemaObj == nil {
			return provider.ChatRequest{}, invalidField("json_schema", "debe ser un objeto JSON Schema")
		}
		responseSchema = rawSchema
	}

	maxTokens := defaultChatTokens
	if rawMax, ok := envelope["max_tokens"]; ok && len(rawMax) > 0 && string(rawMax) != "null" {
		if json.Unmarshal(rawMax, &maxTokens) != nil || maxTokens < 1 || maxTokens > maxChatTokens {
			return provider.ChatRequest{}, invalidField("max_tokens", "debe ser un entero entre 1 y %d", maxChatTokens)
		}
	}

	return provider.ChatRequest{
		System:         system,
		Messages:       msgs,
		ResponseSchema: responseSchema,
		MaxTokens:      maxTokens,
	}, nil
}

func parseEnvelopeAndItems(w http.ResponseWriter, r *http.Request, batchSize, maxRunes int, withPreserveTerms bool) (map[string]json.RawMessage, []provider.TranslationItem, *requestError) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return nil, nil, invalidField("body", "no se pudo leer o pasa de %d bytes", maxBodyBytes)
	}

	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil || envelope == nil {
		return nil, nil, invalidField("body", "debe ser un objeto JSON")
	}
	var rawItems []json.RawMessage
	if raw, ok := envelope["items"]; !ok || json.Unmarshal(raw, &rawItems) != nil || rawItems == nil {
		return nil, nil, invalidField("items", "debe ser una lista")
	}
	if len(rawItems) == 0 {
		return nil, nil, invalidField("items", "no puede estar vacía")
	}
	if len(rawItems) > batchSize {
		return nil, nil, invalidField("items", "tiene %d elementos y el máximo es LLM_BATCH_SIZE=%d", len(rawItems), batchSize)
	}

	items := make([]provider.TranslationItem, len(rawItems))
	seen := make(map[string]int, len(rawItems))
	for i, raw := range rawItems {
		field := fmt.Sprintf("items[%d]", i)
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return nil, nil, invalidField(field, "debe ser un objeto")
		}
		id, ok := nonEmptyString(fields["id"])
		if !ok {
			return nil, nil, invalidField(field+".id", "debe ser un string no vacío")
		}
		if first, dup := seen[id]; dup {
			return nil, nil, invalidField(field+".id", "repite el id de items[%d]", first)
		}
		seen[id] = i
		text, ok := nonEmptyString(fields["text"])
		if !ok {
			return nil, nil, invalidField(field+".text", "debe ser un string con contenido")
		}

		var preserveTerms []string
		if withPreserveTerms {
			var reqErr *requestError
			preserveTerms, reqErr = parsePreserveTerms(fields["preserve_terms"], field+".preserve_terms")
			if reqErr != nil {
				return nil, nil, reqErr
			}
		}

		items[i] = provider.TranslationItem{
			ID:            id,
			Text:          truncateRunes(text, maxRunes),
			PreserveTerms: preserveTerms,
		}
	}
	return envelope, items, nil
}

func parsePreserveTerms(raw json.RawMessage, field string) ([]string, *requestError) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var rawList []json.RawMessage
	if json.Unmarshal(raw, &rawList) != nil || rawList == nil {
		return nil, invalidField(field, "debe ser una lista de strings")
	}
	if len(rawList) > MaxPreserveTerms {
		return nil, invalidField(field, "admite como máximo %d términos", MaxPreserveTerms)
	}
	terms := make([]string, 0, len(rawList))
	for _, rawTerm := range rawList {
		var term string
		if json.Unmarshal(rawTerm, &term) != nil {
			return nil, invalidField(field, "todos los elementos deben ser strings")
		}
		if clean := strings.TrimSpace(term); clean != "" {
			terms = append(terms, clean)
		}
	}
	return terms, nil
}

// nonEmptyString devuelve el string tal cual vino, si es un string con contenido
// después de trim.
func nonEmptyString(raw json.RawMessage) (string, bool) {
	var value string
	if raw == nil || json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" {
		return "", false
	}
	return value, true
}

func truncateRunes(text string, limit int) string {
	count := 0
	for i := range text {
		if count == limit {
			return text[:i]
		}
		count++
	}
	return text
}
