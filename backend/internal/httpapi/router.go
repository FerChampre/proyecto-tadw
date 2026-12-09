package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"

	"dcic-flix26/backend/internal/clients"
	"dcic-flix26/backend/internal/messaging"
	"dcic-flix26/backend/internal/state"
	"dcic-flix26/backend/internal/users"
)

// Dependencies groups all services required by the HTTP router.
type Dependencies struct {
	StateTracker      *state.Tracker
	Users             *users.Store
	CatalogClient     clients.CatalogClient
	RecommenderClient clients.RecommenderClient
	AuditorClient     clients.AuditorClient
	TranslatorClient  clients.TranslatorClient
	ChatbotClient     clients.ChatbotClient
	ReviewPublisher   messaging.ReviewSubmittedPublisher
	Logger            *slog.Logger
}

type server struct {
	stateTracker      *state.Tracker
	users             *users.Store
	catalogClient     clients.CatalogClient
	recommenderClient clients.RecommenderClient
	auditorClient     clients.AuditorClient
	translatorClient  clients.TranslatorClient
	chatbotClient     clients.ChatbotClient
	reviewPublisher   messaging.ReviewSubmittedPublisher
	logger            *slog.Logger
}

// NewRouter constructs the backend HTTP router with /health and /api/* endpoints.
// Patterns are registered without methods so Go 1.22+ ServeMux never emits plain-text 404/405 responses.
func NewRouter(deps Dependencies) http.Handler {
	apiServer := &server{
		stateTracker:      deps.StateTracker,
		users:             deps.Users,
		catalogClient:     deps.CatalogClient,
		recommenderClient: deps.RecommenderClient,
		auditorClient:     deps.AuditorClient,
		translatorClient:  deps.TranslatorClient,
		chatbotClient:     deps.ChatbotClient,
		reviewPublisher:   deps.ReviewPublisher,
		logger:            deps.Logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", requireMethods(apiServer.handleHealth, http.MethodGet))
	mux.HandleFunc("/api/status", requireMethods(apiServer.handleStatus, http.MethodGet))
	mux.HandleFunc("/api/users", requireMethods(apiServer.handleUsers, http.MethodGet))
	mux.HandleFunc("/api/users/{user_id}/reviews", requireMethods(apiServer.handleUserReviews, http.MethodGet))
	mux.HandleFunc("/api/users/{user_id}/recommendations", requireMethods(apiServer.handleUserRecommendations, http.MethodGet))
	mux.HandleFunc("/api/genres", requireMethods(apiServer.handleGenres, http.MethodGet))
	mux.HandleFunc("/api/movies", requireMethods(apiServer.handleMovies, http.MethodGet))
	mux.HandleFunc("/api/movies/{movie_id}", requireMethods(apiServer.handleMovieDetail, http.MethodGet))
	mux.HandleFunc("/api/movies/{movie_id}/reviews", apiServer.handleMovieReviewsDispatch)
	mux.HandleFunc("/api/movies/{movie_id}/similar", requireMethods(apiServer.handleSimilarMovies, http.MethodGet))
	mux.HandleFunc("/api/audit/summary", requireMethods(apiServer.handleAuditSummary, http.MethodGet))
	mux.HandleFunc("/api/audit/records", requireMethods(apiServer.handleAuditRecords, http.MethodGet))
	mux.HandleFunc("/api/chat", requireMethods(apiServer.handleChat, http.MethodPost))
	mux.HandleFunc("/", apiServer.handleNotFound)

	return recoverMiddleware(mux, deps.Logger)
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
