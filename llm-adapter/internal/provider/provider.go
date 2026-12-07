// Package provider habla con el modelo (spec §5). Devuelve lo que dijo el modelo sin
// validar: la validación es la misma para todos los proveedores y vive en inference.
package provider

import (
	"context"
	"encoding/json"
	"errors"
)

// Item es una reseña que va al modelo. El texto ya viene recortado (spec §4.1).
type Item struct {
	ID   string
	Text string
}

// Output es lo que el modelo devolvió para una reseña, como JSON crudo. Si el modelo no
// devolvió nada para esa reseña, los dos campos son nil.
type Output struct {
	Rating        json.RawMessage
	Justification json.RawMessage
}

// TranslationItem es un texto a traducir con términos opcionales a preservar intactos.
type TranslationItem struct {
	ID            string
	Text          string
	PreserveTerms []string
}

// Provider infiere la nota de un grupo de reseñas con una sola llamada al modelo.
//
// Devuelve una salida por ítem, en el mismo orden. Los errores se clasifican con
// ErrUnavailable, ErrUnreadable y ErrConfig; si el contexto se canceló desde afuera,
// devuelve el error del contexto.
type Provider interface {
	Infer(ctx context.Context, items []Item) ([]Output, error)
}

// TranslationProvider traduce un texto individual al idioma destino indicado.
//
// Los errores se clasifican igual que Provider (ErrUnavailable, ErrUnreadable, ErrConfig).
type TranslationProvider interface {
	Translate(ctx context.Context, targetLang string, item TranslationItem) (string, error)
}

// ChatMessage representa un turno en una conversación multi-turno.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest define un pedido de chat generativo con system prompt, historial y esquema opcional.
type ChatRequest struct {
	System         string
	Messages       []ChatMessage
	ResponseSchema json.RawMessage
	MaxTokens      int
}

// ChatProvider responde un turno conversacional (texto plano o JSON según ResponseSchema).
type ChatProvider interface {
	Chat(ctx context.Context, req ChatRequest) (string, error)
}

var (
	// ErrUnavailable: el modelo no respondió a tiempo, rechazó la conexión o respondió
	// 5xx. El pedido completo es 503 (spec §4.4).
	ErrUnavailable = errors.New("modelo no disponible")
	// ErrUnreadable: el modelo respondió, pero no se puede interpretar. Los ítems de esa
	// llamada vuelven con invalid_output (spec §4.3).
	ErrUnreadable = errors.New("respuesta del modelo ilegible")
	// ErrConfig: el modelo rechazó el pedido por configuración (por ejemplo, el modelo no
	// existe). El pedido es 500 (spec §4.4).
	ErrConfig = errors.New("pedido rechazado por configuración")
)
