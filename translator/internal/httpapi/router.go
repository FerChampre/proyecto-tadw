package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"dcic-flix26/translator/internal/client"
	"dcic-flix26/translator/internal/translation"
)

// Translator abstrae translation.Service para el router HTTP.
type Translator interface {
	Translate(ctx context.Context, targetLang string, items []translation.InputItem) ([]translation.OutputItem, translation.Stats, error)
}

type handler struct {
	svc      Translator
	maxItems int
	logger   *slog.Logger
}

type translateResponse struct {
	TargetLang string                   `json:"target_lang"`
	Items      []translation.OutputItem `json:"items"`
}

// NewRouter construye el enrutador HTTP con rutas sin método para respuestas 404/405 JSON estándar.
func NewRouter(svc Translator, maxItems int, logger *slog.Logger) http.Handler {
	h := &handler{svc: svc, maxItems: maxItems, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", requireMethods(h.health, http.MethodGet))
	mux.HandleFunc("/v1/translate", requireMethods(h.translate, http.MethodPost))
	mux.HandleFunc("/", h.notFound)
	return recoverMiddleware(mux, logger)
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) notFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, codeNotFound, "la ruta no existe", nil)
}

func (h *handler) translate(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	targetLang, items, reqErr := parseTranslateRequest(w, r, h.maxItems)
	if reqErr != nil {
		if h.logger != nil {
			h.logger.Info("pedido de traducción inválido", "field", reqErr.field, "reason", reqErr.message)
		}
		writeError(w, http.StatusBadRequest, codeInvalidRequest, reqErr.Error(), map[string]any{"field": reqErr.field})
		return
	}

	results, stats, err := h.svc.Translate(r.Context(), targetLang, items)
	attrs := []any{
		"target_lang", targetLang,
		"items", len(items),
		"cache_hits", stats.CacheHits,
		"cache_misses", stats.CacheMisses,
		"deduped", stats.Deduped,
		"invalid", stats.Invalid,
		"failed", stats.Failed,
		"duration_ms", time.Since(start).Milliseconds(),
	}

	switch {
	case err == nil:
		if h.logger != nil {
			if stats.Failed > 0 {
				h.logger.Warn("traducción parcial: algunos ítems quedaron sin traducir", attrs...)
			} else {
				h.logger.Info("traducción completada", attrs...)
			}
		}
		writeJSON(w, http.StatusOK, translateResponse{TargetLang: targetLang, Items: results})
	case errors.Is(err, client.ErrUnavailable) || r.Context().Err() != nil:
		if h.logger != nil {
			h.logger.Warn("llm-adapter no disponible durante traducción", append(attrs, "err", err.Error())...)
		}
		writeError(w, http.StatusServiceUnavailable, codeDependencyUnavailable, "servicio de traducción temporalmente no disponible", nil)
	default:
		if h.logger != nil {
			h.logger.Error("error interno al traducir", append(attrs, "err", err.Error())...)
		}
		writeError(w, http.StatusInternalServerError, codeInternal, "error interno en traducción", nil)
	}
}

func requireMethods(next http.HandlerFunc, allowed ...string) http.HandlerFunc {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, m := range allowed {
		allowedSet[m] = struct{}{}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := allowedSet[r.Method]; !ok {
			writeMethodNotAllowed(w, allowed...)
			return
		}
		next(w, r)
	}
}

func recoverMiddleware(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				if logger != nil {
					logger.Error("panic recuperado en http", "path", r.URL.Path, "panic", fmt.Sprint(rec))
				}
				writeError(w, http.StatusInternalServerError, codeInternal, "error inesperado", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
