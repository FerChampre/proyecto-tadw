package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"dcic-flix26/translator/internal/translation"
)

const (
	maxBodyBytes     = 4 << 20
	maxPreserveTerms = 20
)

type requestError struct {
	field   string
	message string
}

func (e *requestError) Error() string { return e.field + ": " + e.message }

func invalidField(field, format string, args ...any) *requestError {
	return &requestError{field: field, message: fmt.Sprintf(format, args...)}
}

func parseTranslateRequest(w http.ResponseWriter, r *http.Request, maxItems int) (string, []translation.InputItem, *requestError) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return "", nil, invalidField("body", "no se pudo leer o supera %d bytes", maxBodyBytes)
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	var envelope map[string]json.RawMessage
	if err := decoder.Decode(&envelope); err != nil || envelope == nil {
		return "", nil, invalidField("body", "debe ser un objeto JSON")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return "", nil, invalidField("body", "contiene datos adicionales después del objeto JSON")
	}

	targetLang, ok := nonEmptyString(envelope["target_lang"])
	if !ok || !translation.ValidLang(targetLang) {
		return "", nil, invalidField("target_lang", "debe pertenecer a en, es")
	}

	var rawItems []json.RawMessage
	if raw, exists := envelope["items"]; !exists || json.Unmarshal(raw, &rawItems) != nil || rawItems == nil {
		return "", nil, invalidField("items", "debe ser una lista")
	}
	if len(rawItems) == 0 {
		return "", nil, invalidField("items", "no puede estar vacía")
	}
	if len(rawItems) > maxItems {
		return "", nil, invalidField("items", "tiene %d elementos y el máximo es TRANSLATION_MAX_ITEMS=%d", len(rawItems), maxItems)
	}

	items := make([]translation.InputItem, len(rawItems))
	seen := make(map[string]int, len(rawItems))
	for i, raw := range rawItems {
		field := fmt.Sprintf("items[%d]", i)
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return "", nil, invalidField(field, "debe ser un objeto")
		}
		id, ok := nonEmptyString(fields["id"])
		if !ok {
			return "", nil, invalidField(field+".id", "debe ser un string no vacío")
		}
		if prev, dup := seen[id]; dup {
			return "", nil, invalidField(field+".id", "repite el id de items[%d]", prev)
		}
		seen[id] = i

		text, ok := nonEmptyString(fields["text"])
		if !ok {
			return "", nil, invalidField(field+".text", "debe ser un string con contenido")
		}

		terms, reqErr := parsePreserveTerms(fields["preserve_terms"], field+".preserve_terms")
		if reqErr != nil {
			return "", nil, reqErr
		}

		items[i] = translation.InputItem{
			ID:            id,
			Text:          text,
			PreserveTerms: terms,
		}
	}

	return targetLang, items, nil
}

func nonEmptyString(raw json.RawMessage) (string, bool) {
	var val string
	if raw == nil || json.Unmarshal(raw, &val) != nil || strings.TrimSpace(val) == "" {
		return "", false
	}
	return val, true
}

func parsePreserveTerms(raw json.RawMessage, field string) ([]string, *requestError) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var rawList []json.RawMessage
	if json.Unmarshal(raw, &rawList) != nil || rawList == nil {
		return nil, invalidField(field, "debe ser una lista de strings")
	}
	if len(rawList) > maxPreserveTerms {
		return nil, invalidField(field, "admite como máximo %d términos", maxPreserveTerms)
	}
	terms := make([]string, 0, len(rawList))
	for _, item := range rawList {
		var val string
		if json.Unmarshal(item, &val) != nil {
			return nil, invalidField(field, "todos los elementos deben ser strings")
		}
		if clean := strings.TrimSpace(val); clean != "" {
			terms = append(terms, clean)
		}
	}
	return terms, nil
}
