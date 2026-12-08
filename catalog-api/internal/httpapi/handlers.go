package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"dcic-flix26/catalog-api/internal/normalizer"
	"dcic-flix26/catalog-api/internal/repository"
)

type pageResponse[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

type itemsResponse[T any] struct {
	Items []T `json:"items"`
}

func (apiServer *server) handleHealth(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (apiServer *server) handleNotFound(writer http.ResponseWriter, _ *http.Request) {
	writeError(writer, http.StatusNotFound, ErrCodeNotFound, "route not found", nil)
}

func (apiServer *server) handleMovies(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	if query.Has("ids") {
		movieIDs, validationErr := parseBatchIDs(query.Get("ids"))
		if validationErr != nil {
			writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{"field": validationErr.field})
			return
		}
		items, err := apiServer.repo.GetMoviesByIDs(request.Context(), movieIDs)
		if err != nil {
			apiServer.handleRepoError(writer, "get movies by ids", err)
			return
		}
		if items == nil {
			items = []normalizer.MovieSummary{}
		}
		writeJSON(writer, http.StatusOK, itemsResponse[normalizer.MovieSummary]{Items: items})
		return
	}

	genre := strings.TrimSpace(query.Get("genre"))
	if genre != "" && !normalizer.IsValidGenre(genre) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "genre is not in closed catalog", map[string]string{"field": "genre"})
		return
	}

	page, pageSize, validationErr := parsePagination(query)
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{"field": validationErr.field})
		return
	}

	moviesPage, err := apiServer.repo.ListMovies(request.Context(), repository.ListMoviesFilter{
		Query:    strings.TrimSpace(query.Get("q")),
		Genre:    genre,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		apiServer.handleRepoError(writer, "list movies", err)
		return
	}

	items := moviesPage.Items
	if items == nil {
		items = []normalizer.MovieSummary{}
	}
	writeJSON(writer, http.StatusOK, pageResponse[normalizer.MovieSummary]{
		Items:    items,
		Page:     moviesPage.Page,
		PageSize: moviesPage.PageSize,
		Total:    moviesPage.Total,
	})
}

func (apiServer *server) handleMovieDetail(writer http.ResponseWriter, request *http.Request) {
	rawID := request.PathValue("movie_id")
	if !normalizer.IsValidHexID(rawID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{"field": "movie_id"})
		return
	}
	movieID, _ := bson.ObjectIDFromHex(rawID)

	detail, err := apiServer.repo.GetMovieByID(request.Context(), movieID)
	if err != nil {
		apiServer.handleRepoError(writer, "get movie detail", err)
		return
	}
	writeJSON(writer, http.StatusOK, detail)
}

func (apiServer *server) handleMovieReviews(writer http.ResponseWriter, request *http.Request) {
	rawID := request.PathValue("movie_id")
	if !normalizer.IsValidHexID(rawID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{"field": "movie_id"})
		return
	}
	movieID, _ := bson.ObjectIDFromHex(rawID)

	page, pageSize, validationErr := parsePagination(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{"field": validationErr.field})
		return
	}

	reviewsPage, err := apiServer.repo.ListMovieReviews(request.Context(), movieID, page, pageSize)
	if err != nil {
		apiServer.handleRepoError(writer, "list movie reviews", err)
		return
	}
	writeReviewsPage(writer, reviewsPage)
}

func (apiServer *server) handleUserReviews(writer http.ResponseWriter, request *http.Request) {
	userID := request.PathValue("user_id")
	if !normalizer.IsValidUserID(userID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid user_id format", map[string]string{"field": "user_id"})
		return
	}

	page, pageSize, validationErr := parsePagination(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{"field": validationErr.field})
		return
	}

	reviewsPage, err := apiServer.repo.ListUserReviews(request.Context(), userID, page, pageSize)
	if err != nil {
		apiServer.handleRepoError(writer, "list user reviews", err)
		return
	}
	writeReviewsPage(writer, reviewsPage)
}

func writeReviewsPage(writer http.ResponseWriter, reviewsPage repository.ReviewsPage) {
	items := reviewsPage.Items
	if items == nil {
		items = []normalizer.PublicReview{}
	}
	writeJSON(writer, http.StatusOK, pageResponse[normalizer.PublicReview]{
		Items:    items,
		Page:     reviewsPage.Page,
		PageSize: reviewsPage.PageSize,
		Total:    reviewsPage.Total,
	})
}

func (apiServer *server) handleRepoError(writer http.ResponseWriter, operation string, err error) {
	if errors.Is(err, repository.ErrNotFound) {
		writeError(writer, http.StatusNotFound, ErrCodeNotFound, "resource not found", nil)
		return
	}
	apiServer.logger.Error("mongodb operation failed", "op", operation, "err", err.Error())
	writeError(writer, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, "database temporarily unavailable", nil)
}
