// Package httpapi expone GET /health y POST /v1/rating-inference (spec §3, §4).
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"dcic-flix26/llm-adapter/internal/inference"
	"dcic-flix26/llm-adapter/internal/provider"
)

// Inferer es lo que el router necesita de inference.Service.
type Inferer interface {
	Infer(ctx context.Context, items []provider.Item) ([]inference.Result, inference.Stats, error)
}

type handler struct {
	inferer   Inferer
	batchSize int
	logger    *slog.Logger
}

type inferenceResponse struct {
	Items []inference.Result `json:"items"`
}

// NewRouter arma las rutas. batchSize es LLM_BATCH_SIZE.
func NewRouter(inferer Inferer, batchSize int, logger *slog.Logger) http.Handler {
	h := &handler{inferer: inferer, batchSize: batchSize, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("POST /v1/rating-inference", h.ratingInference)
	mux.HandleFunc("/", h.notFound)
	return h.recoverPanics(mux)
}

// health responde sin consultar al modelo (spec S4).
func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, codeNotFound, "La ruta no existe.",
		map[string]any{"method": r.Method, "path": r.URL.Path})
}

func (h *handler) ratingInference(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	items, reqErr := parseRequest(w, r, h.batchSize)
	if reqErr != nil {
		h.logger.Info("pedido inválido", "field", reqErr.field, "reason", reqErr.message)
		writeError(w, http.StatusBadRequest, codeInvalidRequest, reqErr.Error(),
			map[string]any{"field": reqErr.field})
		return
	}

	results, stats, err := h.inferer.Infer(r.Context(), items)
	attrs := []any{
		"items", len(items), "calls", stats.Calls, "invalid", stats.Invalid,
		"truncated", stats.Truncated, "unreadable", stats.Unreadable,
		"duration_ms", time.Since(start).Milliseconds(),
	}
	switch {
	case err == nil:
		h.logger.Info("inferencia resuelta", attrs...)
		writeJSON(w, http.StatusOK, inferenceResponse{Items: results})
	case errors.Is(err, provider.ErrUnavailable):
		h.logger.Warn("el modelo no está disponible: 503", append(attrs, "err", err.Error())...)
		writeError(w, http.StatusServiceUnavailable, codeDependencyUnavailable,
			"El modelo no respondió a tiempo o no está disponible.", nil)
	case r.Context().Err() != nil:
		// El cliente cortó: nadie va a leer la respuesta.
		h.logger.Warn("el cliente canceló el pedido", attrs...)
		writeError(w, http.StatusServiceUnavailable, codeDependencyUnavailable, "Pedido cancelado.", nil)
	default:
		h.logger.Error("el modelo rechazó el pedido: 500", append(attrs, "err", err.Error())...)
		writeError(w, http.StatusInternalServerError, codeInternal,
			"El modelo rechazó el pedido; revisar la configuración del llm-adapter.", nil)
	}
}

// recoverPanics convierte un panic en un 500 con el formato de 03 §4.1.
func (h *handler) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if value := recover(); value != nil {
				if value == http.ErrAbortHandler {
					panic(value)
				}
				h.logger.Error("panic atendiendo un pedido", "path", r.URL.Path, "panic", value)
				writeError(w, http.StatusInternalServerError, codeInternal, "Error inesperado.", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
