package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"dcic-flix26/backend/internal/clients"
	"dcic-flix26/backend/internal/genres"
	"dcic-flix26/backend/internal/messaging"
	"dcic-flix26/backend/internal/users"
)

type statusResponse struct {
	State    string `json:"state"`
	Features any    `json:"features"`
}

type itemsEnvelope[T any] struct {
	Items []T `json:"items"`
}

type createReviewRequest struct {
	UserID  string     `json:"user_id"`
	Rating  *strictInt `json:"rating"`
	Comment *string    `json:"comment"`
}

type createReviewResponse struct {
	MessageID string `json:"message_id"`
}

type hydratedMovieItem struct {
	ID     string                   `json:"id"`
	Title  string                   `json:"title"`
	Year   *int                     `json:"year"`
	Genres []string                 `json:"genres"`
	Poster *string                  `json:"poster"`
	IMDB   clients.MovieSummaryIMDB `json:"imdb"`
	Score  float64                  `json:"score"`
}

type userRecommendationsResponse struct {
	Strategy string              `json:"strategy"`
	Items    []hydratedMovieItem `json:"items"`
}

func (apiServer *server) handleHealth(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (apiServer *server) handleNotFound(writer http.ResponseWriter, _ *http.Request) {
	writeError(writer, http.StatusNotFound, ErrCodeNotFound, "route not found", nil)
}

func (apiServer *server) handleStatus(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, statusResponse{
		State:    string(apiServer.stateTracker.Current()),
		Features: apiServer.stateTracker.Features(),
	})
}

func (apiServer *server) handleUsers(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, itemsEnvelope[users.PublicUser]{
		Items: apiServer.users.ListPublic(),
	})
}

func (apiServer *server) handleGenres(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, itemsEnvelope[string]{
		Items: genres.All(),
	})
}

func (apiServer *server) handleMovies(writer http.ResponseWriter, request *http.Request) {
	forwardedQuery, validationErr := parseMovieListQuery(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	raw, err := apiServer.catalogClient.ListMovies(request.Context(), forwardedQuery)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}
	writeRawJSON(writer, http.StatusOK, raw)
}

func (apiServer *server) handleMovieDetail(writer http.ResponseWriter, request *http.Request) {
	movieID := request.PathValue("movie_id")
	if !isValidHexID(movieID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{
			"field": "movie_id",
		})
		return
	}

	raw, err := apiServer.catalogClient.GetMovie(request.Context(), movieID)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}
	writeRawJSON(writer, http.StatusOK, raw)
}

func (apiServer *server) handleMovieReviewsDispatch(writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet:
		apiServer.handleMovieReviews(writer, request)
	case http.MethodPost:
		apiServer.handleCreateMovieReview(writer, request)
	default:
		writeMethodNotAllowed(writer, http.MethodGet, http.MethodPost)
	}
}

func (apiServer *server) handleMovieReviews(writer http.ResponseWriter, request *http.Request) {
	movieID := request.PathValue("movie_id")
	if !isValidHexID(movieID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{
			"field": "movie_id",
		})
		return
	}

	page, pageSize, validationErr := parsePagination(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	query := url.Values{}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(pageSize))

	raw, err := apiServer.catalogClient.ListMovieReviews(request.Context(), movieID, query)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}
	writeRawJSON(writer, http.StatusOK, raw)
}

func (apiServer *server) handleUserReviews(writer http.ResponseWriter, request *http.Request) {
	userID := request.PathValue("user_id")
	if !users.IsValidFormat(userID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid user_id format", map[string]string{
			"field": "user_id",
		})
		return
	}
	if !apiServer.users.Exists(userID) {
		writeError(writer, http.StatusNotFound, ErrCodeNotFound, "user not found", nil)
		return
	}

	page, pageSize, validationErr := parsePagination(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	query := url.Values{}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(pageSize))

	raw, err := apiServer.catalogClient.ListUserReviews(request.Context(), userID, query)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}
	writeRawJSON(writer, http.StatusOK, raw)
}

func (apiServer *server) handleCreateMovieReview(writer http.ResponseWriter, request *http.Request) {
	if !apiServer.stateTracker.CanVote() {
		writeError(writer, http.StatusServiceUnavailable, ErrCodeNotReady, "review submission is not enabled until curation finishes", map[string]string{
			"state": string(apiServer.stateTracker.Current()),
		})
		return
	}

	movieID := request.PathValue("movie_id")
	if !isValidHexID(movieID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{
			"field": "movie_id",
		})
		return
	}

	decoder := json.NewDecoder(io.LimitReader(request.Body, 1<<20))
	var payload createReviewRequest
	if err := decoder.Decode(&payload); err != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid JSON request body", nil)
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "unexpected trailing JSON data", nil)
		return
	}

	userRecord, ok := apiServer.users.Get(payload.UserID)
	if !ok {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "unknown or invalid user_id", map[string]string{
			"field": "user_id",
		})
		return
	}

	if payload.Rating == nil || payload.Rating.val < 1 || payload.Rating.val > 5 {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "rating must be an integer between 1 and 5", map[string]string{
			"field": "rating",
		})
		return
	}

	if payload.Comment == nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "comment is required", map[string]string{
			"field": "comment",
		})
		return
	}
	trimmedComment := strings.TrimSpace(*payload.Comment)
	commentLen := utf8.RuneCountInString(trimmedComment)
	if commentLen < 1 || commentLen > 2000 {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "comment length must be between 1 and 2000 characters", map[string]string{
			"field": "comment",
		})
		return
	}

	exists, err := apiServer.catalogClient.MovieExists(request.Context(), movieID)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}
	if !exists {
		writeError(writer, http.StatusNotFound, ErrCodeNotFound, "movie not found", nil)
		return
	}

	messageID := uuid.NewString()
	submittedAt := time.Now().UTC()
	event := messaging.ReviewSubmittedEvent{
		MessageID:   messageID,
		MovieID:     movieID,
		UserID:      userRecord.UserID,
		UserName:    userRecord.UserName,
		UserEmail:   userRecord.UserEmail,
		Rating:      payload.Rating.val,
		Comment:     trimmedComment,
		SubmittedAt: submittedAt,
	}

	if err := apiServer.reviewPublisher.PublishReviewSubmitted(request.Context(), event); err != nil {
		if apiServer.logger != nil {
			apiServer.logger.Error("failed to publish review.submitted", "err", err.Error(), "movie_id", movieID, "user_id", userRecord.UserID)
		}
		writeError(writer, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, "message broker temporarily unavailable", nil)
		return
	}

	writeJSON(writer, http.StatusAccepted, createReviewResponse{MessageID: messageID})
}

func (apiServer *server) handleUserRecommendations(writer http.ResponseWriter, request *http.Request) {
	if !apiServer.stateTracker.CanRecommend() {
		writeError(writer, http.StatusServiceUnavailable, ErrCodeNotReady, "recommendations are not ready yet", map[string]string{
			"state": string(apiServer.stateTracker.Current()),
		})
		return
	}

	userID := request.PathValue("user_id")
	if !users.IsValidFormat(userID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid user_id format", map[string]string{
			"field": "user_id",
		})
		return
	}
	if !apiServer.users.Exists(userID) {
		writeError(writer, http.StatusNotFound, ErrCodeNotFound, "user not found", nil)
		return
	}

	limit, validationErr := parseLimit(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	recs, err := apiServer.recommenderClient.GetUserRecommendations(request.Context(), userID, limit)
	if err != nil {
		apiServer.handleUpstreamError(writer, "recommender", err)
		return
	}

	hydrated, err := apiServer.hydrateRecommendations(request, recs.Items)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}

	writeJSON(writer, http.StatusOK, userRecommendationsResponse{
		Strategy: recs.Strategy,
		Items:    hydrated,
	})
}

func (apiServer *server) handleSimilarMovies(writer http.ResponseWriter, request *http.Request) {
	if !apiServer.stateTracker.CanRecommend() {
		writeError(writer, http.StatusServiceUnavailable, ErrCodeNotReady, "recommendations are not ready yet", map[string]string{
			"state": string(apiServer.stateTracker.Current()),
		})
		return
	}

	movieID := request.PathValue("movie_id")
	if !isValidHexID(movieID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{
			"field": "movie_id",
		})
		return
	}

	limit, validationErr := parseLimit(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	similar, err := apiServer.recommenderClient.GetSimilarMovies(request.Context(), movieID, limit)
	if err != nil {
		apiServer.handleUpstreamError(writer, "recommender", err)
		return
	}

	hydrated, err := apiServer.hydrateRecommendations(request, similar.Items)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}

	writeJSON(writer, http.StatusOK, itemsEnvelope[hydratedMovieItem]{
		Items: hydrated,
	})
}

func (apiServer *server) hydrateRecommendations(request *http.Request, items []clients.RecommendationItem) ([]hydratedMovieItem, error) {
	if len(items) == 0 {
		return []hydratedMovieItem{}, nil
	}

	movieIDs := make([]string, 0, len(items))
	for _, item := range items {
		movieIDs = append(movieIDs, item.MovieID)
	}

	summaries, err := apiServer.catalogClient.GetMoviesByIDs(request.Context(), movieIDs)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]clients.MovieSummary, len(summaries))
	for _, summary := range summaries {
		byID[summary.ID] = summary
	}

	hydrated := make([]hydratedMovieItem, 0, len(items))
	for _, item := range items {
		summary, found := byID[item.MovieID]
		if !found {
			continue
		}
		genresList := summary.Genres
		if genresList == nil {
			genresList = []string{}
		}
		hydrated = append(hydrated, hydratedMovieItem{
			ID:     summary.ID,
			Title:  summary.Title,
			Year:   summary.Year,
			Genres: genresList,
			Poster: summary.Poster,
			IMDB:   summary.IMDB,
			Score:  item.Score,
		})
	}
	return hydrated, nil
}

func (apiServer *server) handleAuditSummary(writer http.ResponseWriter, request *http.Request) {
	raw, err := apiServer.auditorClient.GetSummary(request.Context())
	if err != nil {
		apiServer.handleUpstreamError(writer, "auditor", err)
		return
	}
	writeRawJSON(writer, http.StatusOK, raw)
}

func (apiServer *server) handleAuditRecords(writer http.ResponseWriter, request *http.Request) {
	raw, err := apiServer.auditorClient.GetRecords(request.Context(), request.URL.Query())
	if err != nil {
		apiServer.handleUpstreamError(writer, "auditor", err)
		return
	}
	writeRawJSON(writer, http.StatusOK, raw)
}

func (apiServer *server) handleUpstreamError(writer http.ResponseWriter, serviceName string, err error) {
	if errors.Is(err, clients.ErrNotFound) {
		writeError(writer, http.StatusNotFound, ErrCodeNotFound, "resource not found", nil)
		return
	}
	var badReq *clients.BadRequestError
	if errors.As(err, &badReq) {
		writeRawJSON(writer, http.StatusBadRequest, badReq.Body)
		return
	}
	if apiServer.logger != nil {
		apiServer.logger.Error("upstream dependency unavailable", "dependency", serviceName, "err", err.Error())
	}
	writeError(writer, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, serviceName+" temporarily unavailable", nil)
}
