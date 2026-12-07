package provider

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// FakeJustification es la justificación fija del proveedor fake (spec §5).
const FakeJustification = "Nota generada por el proveedor fake, sin LLM."

// Fake no llama a ningún modelo: la nota sale del id (plan §4.5).
type Fake struct{}

// FakeRating es la nota determinista de un id: los 4 primeros bytes de sha256(id),
// módulo 5, más 1. Es la misma regla que el LLM falso de los tests del sanitizer.
func FakeRating(id string) int {
	sum := sha256.Sum256([]byte(id))
	return int(binary.BigEndian.Uint32(sum[:4])%5) + 1
}

// Infer devuelve una nota por ítem sin errores, salvo que el contexto ya esté cancelado.
func (Fake) Infer(ctx context.Context, items []Item) ([]Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	justification, _ := json.Marshal(FakeJustification)
	outputs := make([]Output, len(items))
	for i, item := range items {
		outputs[i] = Output{
			Rating:        json.RawMessage(strconv.Itoa(FakeRating(item.ID))),
			Justification: justification,
		}
	}
	return outputs, nil
}

// Translate devuelve una traducción determinista sin contactar ningún modelo externo.
func (Fake) Translate(ctx context.Context, targetLang string, item TranslationItem) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return fmt.Sprintf("[%s] %s", targetLang, strings.TrimSpace(item.Text)), nil
}

// Chat devuelve una respuesta determinista para pruebas sin LLM real.
func (Fake) Chat(ctx context.Context, req ChatRequest) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(req.ResponseSchema) > 0 {
		return `{"intent":"search","query":"inception","off_topic":false}`, nil
	}
	return "Fake cinephile assistant reply.", nil
}
