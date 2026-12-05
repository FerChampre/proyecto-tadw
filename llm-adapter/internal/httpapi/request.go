package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"dcic-flix26/llm-adapter/internal/provider"
)

// MaxTextRunes es el largo máximo del texto que va al modelo: el máximo de una reseña
// nueva (spec §4.1, RF-BE-04). Lo que pase se recorta.
const MaxTextRunes = 2000

// maxBodyBytes acota el cuerpo del pedido: 20 reseñas de 2.000 caracteres son unos 40 KB.
const maxBodyBytes = 1 << 20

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
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return nil, invalidField("body", "no se pudo leer o pasa de %d bytes", maxBodyBytes)
	}

	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil || envelope == nil {
		return nil, invalidField("body", "debe ser un objeto JSON")
	}
	var rawItems []json.RawMessage
	if raw, ok := envelope["items"]; !ok || json.Unmarshal(raw, &rawItems) != nil || rawItems == nil {
		return nil, invalidField("items", "debe ser una lista")
	}
	if len(rawItems) == 0 {
		return nil, invalidField("items", "no puede estar vacía")
	}
	if len(rawItems) > batchSize {
		return nil, invalidField("items", "tiene %d reseñas y el máximo es LLM_BATCH_SIZE=%d", len(rawItems), batchSize)
	}

	items := make([]provider.Item, len(rawItems))
	seen := make(map[string]int, len(rawItems))
	for i, raw := range rawItems {
		field := fmt.Sprintf("items[%d]", i)
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return nil, invalidField(field, "debe ser un objeto")
		}
		id, ok := nonEmptyString(fields["id"])
		if !ok {
			return nil, invalidField(field+".id", "debe ser un string no vacío")
		}
		if first, dup := seen[id]; dup {
			return nil, invalidField(field+".id", "repite el id de items[%d]", first)
		}
		seen[id] = i
		text, ok := nonEmptyString(fields["text"])
		if !ok {
			return nil, invalidField(field+".text", "debe ser un string con contenido")
		}
		items[i] = provider.Item{ID: id, Text: truncateRunes(text, MaxTextRunes)}
	}
	return items, nil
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
