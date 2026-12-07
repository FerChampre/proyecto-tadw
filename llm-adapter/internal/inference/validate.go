package inference

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode"

	"dcic-flix26/llm-adapter/internal/provider"
)

// MaxJustificationRunes es el largo máximo de una justificación válida (spec §4.2).
const MaxJustificationRunes = 300

// ErrorInvalidOutput es el único error por ítem (05 §5).
const ErrorInvalidOutput = "invalid_output"

// Result es un ítem de la respuesta (spec §4.2). Los punteros nil salen como null.
type Result struct {
	ID            string  `json:"id"`
	Rating        *int    `json:"rating"`
	Justification *string `json:"justification"`
	Error         *string `json:"error"`
}

func invalid(id string) Result {
	code := ErrorInvalidOutput
	return Result{ID: id, Error: &code}
}

// validate convierte la salida del modelo para una reseña en un ítem de la respuesta
// (spec §4.3). Devuelve si la justificación se recortó.
func validate(id string, out provider.Output) (Result, bool) {
	rating, ok := parseRating(out.Rating)
	if !ok {
		return invalid(id), false
	}
	var justification string
	if out.Justification == nil || json.Unmarshal(out.Justification, &justification) != nil {
		return invalid(id), false
	}
	justification = strings.TrimSpace(justification)
	if justification == "" {
		return invalid(id), false
	}
	justification, cutByCap := trimCappedJustification(justification)
	justification, truncated := truncateJustification(justification)
	truncated = truncated || cutByCap
	return Result{ID: id, Rating: &rating, Justification: &justification}, truncated
}

// parseRating acepta solo un entero JSON entre 1 y 5. Se mira el texto crudo para no
// depender de cómo convierte tipos encoding/json: "4", 4.0, 4.5, 7 y true no valen.
func parseRating(raw json.RawMessage) (int, bool) {
	text := bytes.TrimSpace(raw)
	if len(text) != 1 || text[0] < '1' || text[0] > '5' {
		return 0, false
	}
	return int(text[0] - '0'), true
}

// truncateJustification recorta a 300 runas como máximo, en el último espacio dentro de
// ese límite, o justo en el límite si no hay espacios (spec A4).
func truncateJustification(text string) (string, bool) {
	runes := []rune(text)
	if len(runes) <= MaxJustificationRunes {
		return text, false
	}
	cut := runes[:MaxJustificationRunes]
	for i := len(cut) - 1; i > 0; i-- {
		if unicode.IsSpace(cut[i]) {
			cut = cut[:i]
			break
		}
	}
	return strings.TrimRightFunc(string(cut), unicode.IsSpace), true
}

// trimCappedJustification arregla una justificación que chocó contra el tope del
// esquema. Con maxLength, ollama obliga al modelo a cerrar el string en ese carácter,
// aunque esté en mitad de una palabra: un texto de MaxJustificationChars runas o más que
// no termina en . ! ? se considera cortado. Se recorta en el último fin de oración si
// está en la segunda mitad; si no, en el último espacio, sin ,;: finales y con "…".
func trimCappedJustification(text string) (string, bool) {
	runes := []rune(text)
	if len(runes) < provider.MaxJustificationChars || strings.ContainsRune(".!?", runes[len(runes)-1]) {
		return text, false
	}
	for i := len(runes) - 1; i >= len(runes)/2; i-- {
		if strings.ContainsRune(".!?", runes[i]) {
			return string(runes[:i+1]), true
		}
	}
	for i := len(runes) - 1; i > 0; i-- {
		if unicode.IsSpace(runes[i]) {
			cut := strings.TrimRightFunc(string(runes[:i]), func(r rune) bool {
				return unicode.IsSpace(r) || strings.ContainsRune(",;:", r)
			})
			if cut == "" {
				break
			}
			return cut + "…", true
		}
	}
	return text, false // una sola palabra larga: no hay dónde cortar
}
