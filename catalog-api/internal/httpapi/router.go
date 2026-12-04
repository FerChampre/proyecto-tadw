package httpapi

import (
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
func NewRouter(repo repository.CatalogReader, stateTracker *state.Tracker, logger *slog.Logger) http.Handler {
	apiServer := &server{
		repo:         repo,
		stateTracker: stateTracker,
		logger:       logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", apiServer.handleHealth)
	mux.HandleFunc("GET /v1/movies", apiServer.handleMovies)
	mux.HandleFunc("GET /v1/movies/{movie_id}", apiServer.handleMovieDetail)
	mux.HandleFunc("GET /v1/movies/{movie_id}/reviews", apiServer.handleMovieReviews)
	mux.HandleFunc("GET /v1/users/{user_id}/reviews", apiServer.handleUserReviews)
	mux.HandleFunc("GET /v1/export/movies", apiServer.handleExportMovies)
	mux.HandleFunc("GET /v1/export/ratings", apiServer.handleExportRatings)

	return mux
}
