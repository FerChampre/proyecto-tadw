package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"

	"dcic-flix26/catalog-api/internal/repository"
	"dcic-flix26/catalog-api/internal/state"
)

type server struct {
	repo         repository.CatalogReader
	stateTracker *state.Tracker
	logger       *slog.Logger
}

// NewRouter constructs the catalog-api HTTP router with /health and /v1 endpoints.
// Patterns are registered without methods so Go 1.22+ ServeMux never emits plain-text 404/405 responses.
func NewRouter(repo repository.CatalogReader, stateTracker *state.Tracker, logger *slog.Logger) http.Handler {
	apiServer := &server{
		repo:         repo,
		stateTracker: stateTracker,
		logger:       logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", requireMethods(apiServer.handleHealth, http.MethodGet))
	mux.HandleFunc("/v1/movies", requireMethods(apiServer.handleMovies, http.MethodGet))
	mux.HandleFunc("/v1/movies/{movie_id}", requireMethods(apiServer.handleMovieDetail, http.MethodGet))
	mux.HandleFunc("/v1/movies/{movie_id}/reviews", requireMethods(apiServer.handleMovieReviews, http.MethodGet))
	mux.HandleFunc("/v1/users/{user_id}/reviews", requireMethods(apiServer.handleUserReviews, http.MethodGet))
	mux.HandleFunc("/v1/export/movies", requireMethods(apiServer.handleExportMovies, http.MethodGet))
	mux.HandleFunc("/v1/export/ratings", requireMethods(apiServer.handleExportRatings, http.MethodGet))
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

func requireMethods(next http.HandlerFunc, allowed ...string) http.HandlerFunc {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, method := range allowed {
		allowedSet[method] = struct{}{}
	}
	return func(writer http.ResponseWriter, request *http.Request) {
		if _, ok := allowedSet[request.Method]; !ok {
			writeMethodNotAllowed(writer, allowed...)
			return
		}
		next(writer, request)
	}
}
