package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"dcic-flix26/chatbot/internal/chat"
	"dcic-flix26/chatbot/internal/clients"
)

// Chatter abstrae el servicio conversacional para testear el router HTTP en aislamiento.
type Chatter interface {
	Turn(ctx context.Context, input chat.TurnInput) (chat.TurnOutput, error)
}

type server struct {
	chatter Chatter
	logger  *slog.Logger
}

// NewRouter construye el router HTTP de chatbot con /health, /v1/chat y errores JSON.
// Se registran rutas sin método para evitar respuestas 404/405 en texto plano de net/http.
func NewRouter(chatter Chatter, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	s := &server{chatter: chatter, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", requireMethods(s.handleHealth, http.MethodGet))
	mux.HandleFunc("/v1/chat", requireMethods(s.handleChat, http.MethodPost))
	mux.HandleFunc("/", s.handleNotFound)
	return recoverMiddleware(mux, logger)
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

func (s *server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) handleNotFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, ErrCodeNotFound, "route not found", nil)
}

func (s *server) handleChat(w http.ResponseWriter, r *http.Request) {
	if s.chatter == nil {
		writeError(w, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, "chat service is not configured", nil)
		return
	}
	start := time.Now()
	input, valErr := parseChatRequest(w, r)
	if valErr != nil {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidRequest, valErr.message, map[string]string{"field": valErr.field})
		return
	}

	out, err := s.chatter.Turn(r.Context(), input)
	if err != nil {
		s.logger.Warn("chat request failed", "lang", input.Lang, "duration_ms", time.Since(start).Milliseconds(), "err", err.Error())
		if errors.Is(err, clients.ErrDependencyUnavailable) || r.Context().Err() != nil {
			writeError(w, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, "upstream service unavailable", nil)
			return
		}
		writeError(w, http.StatusInternalServerError, ErrCodeInternal, "unexpected internal error", nil)
		return
	}
	if out.Movies == nil {
		out.Movies = []clients.MovieSummary{}
	}
	writeJSON(w, http.StatusOK, out)
}

func recoverMiddleware(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				if logger != nil {
					logger.Error("panic serving request", "path", r.URL.Path, "panic", rec)
				}
				writeError(w, http.StatusInternalServerError, ErrCodeInternal, "unexpected internal error", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
