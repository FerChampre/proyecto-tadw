package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"

	"dcic-flix26/auditor/internal/repository"
)

type server struct {
	reader repository.AuditReader
	logger *slog.Logger
}

// NewRouter creates the HTTP handler exposing strictly /health, /v1/summary, and /v1/records.
// Patterns are registered without methods so Go 1.22+ ServeMux never emits plain-text 404/405 responses.
func NewRouter(reader repository.AuditReader, logger *slog.Logger) http.Handler {
	apiServer := &server{
		reader: reader,
		logger: logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", requireGET(apiServer.handleHealth))
	mux.HandleFunc("/v1/summary", requireGET(apiServer.handleSummary))
	mux.HandleFunc("/v1/records", requireGET(apiServer.handleRecords))
	mux.HandleFunc("/", apiServer.handleNotFound)

	return recoverMiddleware(mux, logger)
}

func recoverMiddleware(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				if logger != nil {
					logger.Error("panic recovered in http handler", "panic", fmt.Sprint(recovered))
				}
				writeError(writer, http.StatusInternalServerError, ErrCodeInternal, "internal server error", nil)
			}
		}()
		next.ServeHTTP(writer, request)
	})
}

func requireGET(next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			writeMethodNotAllowed(writer)
			return
		}
		next(writer, request)
	}
}
