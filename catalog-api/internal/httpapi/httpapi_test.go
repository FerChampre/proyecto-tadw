package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"dcic-flix26/catalog-api/internal/logging"
	"dcic-flix26/catalog-api/internal/normalizer"
	"dcic-flix26/catalog-api/internal/repository"
	"dcic-flix26/catalog-api/internal/state"
)

type fakeCatalogRepo struct {
	listMoviesFn      func(ctx context.Context, filter repository.ListMoviesFilter) (repository.MoviesPage, error)
	getMoviesByIDsFn  func(ctx context.Context, ids []bson.ObjectID) ([]normalizer.MovieSummary, error)
	getMovieByIDFn    func(ctx context.Context, id bson.ObjectID) (normalizer.MovieDetail, error)
	listMovieRevFn    func(ctx context.Context, movieID bson.ObjectID, page, pageSize int) (repository.ReviewsPage, error)
	listUserRevFn     func(ctx context.Context, userID string, page, pageSize int) (repository.ReviewsPage, error)
	streamMoviesFn    func(ctx context.Context, onReady func() error, emit func(normalizer.ExportMovie) error) error
	streamRatingsFn   func(ctx context.Context, onReady func() error, emit func(normalizer.ExportRating) error) error
}

func (fake *fakeCatalogRepo) ListMovies(ctx context.Context, filter repository.ListMoviesFilter) (repository.MoviesPage, error) {
	return fake.listMoviesFn(ctx, filter)
}
func (fake *fakeCatalogRepo) GetMoviesByIDs(ctx context.Context, ids []bson.ObjectID) ([]normalizer.MovieSummary, error) {
	return fake.getMoviesByIDsFn(ctx, ids)
}
func (fake *fakeCatalogRepo) GetMovieByID(ctx context.Context, id bson.ObjectID) (normalizer.MovieDetail, error) {
	return fake.getMovieByIDFn(ctx, id)
}
func (fake *fakeCatalogRepo) ListMovieReviews(ctx context.Context, movieID bson.ObjectID, page, pageSize int) (repository.ReviewsPage, error) {
	return fake.listMovieRevFn(ctx, movieID, page, pageSize)
}
func (fake *fakeCatalogRepo) ListUserReviews(ctx context.Context, userID string, page, pageSize int) (repository.ReviewsPage, error) {
	return fake.listUserRevFn(ctx, userID, page, pageSize)
}
func (fake *fakeCatalogRepo) StreamExportMovies(ctx context.Context, onReady func() error, emit func(normalizer.ExportMovie) error) error {
	return fake.streamMoviesFn(ctx, onReady, emit)
}
func (fake *fakeCatalogRepo) StreamExportRatings(ctx context.Context, onReady func() error, emit func(normalizer.ExportRating) error) error {
	return fake.streamRatingsFn(ctx, onReady, emit)
}

func TestHealthEndpoint(t *testing.T) {
	var logBuf bytes.Buffer
	tracker := state.NewTracker()
	router := NewRouter(&fakeCatalogRepo{}, tracker, logging.New(&logBuf))

	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected JSON content-type, got %q", contentType)
	}
	var body map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || body["status"] != "ok" {
		t.Fatalf("unexpected health body: %s", recorder.Body.String())
	}
}

func TestListMovies_DefaultsValidationAndFilters(t *testing.T) {
	var captured repository.ListMoviesFilter
	repo := &fakeCatalogRepo{
		listMoviesFn: func(_ context.Context, filter repository.ListMoviesFilter) (repository.MoviesPage, error) {
			captured = filter
			releaseYear := 2001
			return repository.MoviesPage{
				Items: []normalizer.MovieSummary{{
					ID:     "573a13a4f29313caabd10527",
					Title:  "The Matrix",
					Year:   &releaseYear,
					Genres: []string{"Action", "Sci-Fi"},
				}},
				Page:     filter.Page,
				PageSize: filter.PageSize,
				Total:    1,
			}, nil
		},
	}
	router := NewRouter(repo, state.NewTracker(), logging.New(&bytes.Buffer{}))

	// Defaults.
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if captured.Page != 1 || captured.PageSize != 24 {
		t.Fatalf("expected default pagination 1/24, got %d/%d", captured.Page, captured.PageSize)
	}

	// Custom q, genre, page, page_size.
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies?q=matrix&genre=Sci-Fi&page=2&page_size=10", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if captured.Query != "matrix" || captured.Genre != "Sci-Fi" || captured.Page != 2 || captured.PageSize != 10 {
		t.Fatalf("unexpected filter captured: %+v", captured)
	}

	// Invalid requests.
	for _, endpointURL := range []string{
		"/v1/movies?genre=InvalidGenre",
		"/v1/movies?page=0",
		"/v1/movies?page_size=101",
		"/v1/movies?page=abc",
	} {
		recorder = httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, endpointURL, nil))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d (%s)", endpointURL, recorder.Code, recorder.Body.String())
		}
		var errResp map[string]map[string]any
		_ = json.Unmarshal(recorder.Body.Bytes(), &errResp)
		if errResp["error"]["code"] != ErrCodeInvalidRequest {
			t.Fatalf("%s: expected invalid_request code, got %v", endpointURL, errResp)
		}
	}
}

func TestMoviesBatchIDs_DeduplicatesPreservesOrderAndIgnoresOtherParams(t *testing.T) {
	idB := "573a1397f29313caabce8475"
	idA := "573a13a4f29313caabd10527"
	var receivedIDs []bson.ObjectID

	repo := &fakeCatalogRepo{
		getMoviesByIDsFn: func(_ context.Context, ids []bson.ObjectID) ([]normalizer.MovieSummary, error) {
			receivedIDs = ids
			return []normalizer.MovieSummary{
				{ID: idB, Title: "B", Genres: []string{}},
				{ID: idA, Title: "A", Genres: []string{}},
			}, nil
		},
	}
	router := NewRouter(repo, state.NewTracker(), logging.New(&bytes.Buffer{}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/v1/movies?ids=%s,%s,%s&genre=InvalidGenre&page=0", idB, idA, idB), nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", recorder.Code, recorder.Body.String())
	}
	if len(receivedIDs) != 2 || receivedIDs[0].Hex() != idB || receivedIDs[1].Hex() != idA {
		t.Fatalf("expected deduplicated ordered IDs [%s %s], got %v", idB, idA, receivedIDs)
	}

	// Over 100 IDs.
	many := make([]string, 101)
	for index := range many {
		many[index] = idA
	}
	for _, endpointURL := range []string{
		"/v1/movies?ids=",
		"/v1/movies?ids=bad-hex",
		"/v1/movies?ids=" + strings.Join(many, ","),
	} {
		recorder = httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, endpointURL, nil))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d", endpointURL, recorder.Code)
		}
	}
}

func TestMovieDetailAndReviewsEndpoints(t *testing.T) {
	validID := "573a13a4f29313caabd10527"
	missingID := "573a13a4f29313caabd99999"

	repo := &fakeCatalogRepo{
		getMovieByIDFn: func(_ context.Context, id bson.ObjectID) (normalizer.MovieDetail, error) {
			if id.Hex() == missingID {
				return normalizer.MovieDetail{}, repository.ErrNotFound
			}
			return normalizer.MovieDetail{
				ID:        id.Hex(),
				Title:     "Detail",
				Genres:    []string{},
				Cast:      []string{},
				Directors: []string{},
				Writers:   []string{},
				Countries: []string{},
				Languages: []string{},
				Type:      "movie",
			}, nil
		},
		listMovieRevFn: func(_ context.Context, movieID bson.ObjectID, page, pageSize int) (repository.ReviewsPage, error) {
			if movieID.Hex() == missingID {
				return repository.ReviewsPage{}, repository.ErrNotFound
			}
			rating := 5
			return repository.ReviewsPage{
				Items: []normalizer.PublicReview{{
					ID:       "6af3753e68313c9a2da138a5",
					MovieID:  movieID.Hex(),
					UserID:   "usr_0001",
					UserName: "Alice",
					Rating:   &rating,
				}},
				Page:     page,
				PageSize: pageSize,
				Total:    1,
			}, nil
		},
		listUserRevFn: func(_ context.Context, userID string, page, pageSize int) (repository.ReviewsPage, error) {
			return repository.ReviewsPage{Items: []normalizer.PublicReview{}, Page: page, PageSize: pageSize, Total: 0}, nil
		},
	}
	router := NewRouter(repo, state.NewTracker(), logging.New(&bytes.Buffer{}))

	// Movie detail 200, 400, 404.
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies/"+validID, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200 detail, got %d", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies/bad-hex", nil))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 detail, got %d", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies/"+missingID, nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected 404 detail, got %d", recorder.Code)
	}

	// Movie reviews 200 & 404.
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies/"+validID+"/reviews", nil))
	if recorder.Code != http.StatusOK || strings.Contains(recorder.Body.String(), "user_email") {
		t.Fatalf("unexpected movie reviews response: %d %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies/"+missingID+"/reviews", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected 404 movie reviews, got %d", recorder.Code)
	}

	// User reviews canonical range usr_0001..usr_2000.
	for _, badUser := range []string{"invalid", "usr_0000", "usr_2001", "usr_42"} {
		recorder = httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/users/"+badUser+"/reviews", nil))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("user %q: expected 400, got %d", badUser, recorder.Code)
		}
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/users/usr_1999/reviews", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid user with empty reviews, got %d", recorder.Code)
	}
}

func TestExportEndpoints_StateGatingAndNDJSONStreaming(t *testing.T) {
	tracker := state.NewTracker()
	repo := &fakeCatalogRepo{
		streamMoviesFn: func(_ context.Context, onReady func() error, emit func(normalizer.ExportMovie) error) error {
			if err := onReady(); err != nil {
				return err
			}
			releaseYear := 2001
			if err := emit(normalizer.ExportMovie{ID: "id1", Title: "Movie 1", Year: &releaseYear, Genres: []string{"Drama"}, Directors: []string{}, Cast: []string{}, Writers: []string{}, Countries: []string{}, Languages: []string{}, Type: "movie"}); err != nil {
				return err
			}
			return emit(normalizer.ExportMovie{ID: "id2", Title: "Movie 2", Genres: []string{}, Directors: []string{}, Cast: []string{}, Writers: []string{}, Countries: []string{}, Languages: []string{}, Type: "movie"})
		},
		streamRatingsFn: func(_ context.Context, onReady func() error, emit func(normalizer.ExportRating) error) error {
			if err := onReady(); err != nil {
				return err
			}
			rating := 5
			return emit(normalizer.ExportRating{UserID: "usr_0001", MovieID: "id1", Rating: &rating})
		},
	}
	router := NewRouter(repo, tracker, logging.New(&bytes.Buffer{}))

	// Blocked in initializing and curation_started.
	for _, currentState := range []state.State{state.Initializing, state.CurationStarted} {
		if currentState != state.Initializing {
			tracker.Apply("start", currentState)
		}
		for _, path := range []string{"/v1/export/movies", "/v1/export/ratings"} {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
			if recorder.Code != http.StatusServiceUnavailable {
				t.Fatalf("%s in %s: expected 503, got %d", path, currentState, recorder.Code)
			}
			if recorder.Header().Get("Retry-After") == "" {
				t.Fatalf("expected Retry-After header on 503")
			}
			var errResp map[string]any
			_ = json.Unmarshal(recorder.Body.Bytes(), &errResp)
			errObj := errResp["error"].(map[string]any)
			details := errObj["details"].(map[string]any)
			if errObj["code"] != ErrCodeNotReady || details["state"] != string(currentState) {
				t.Fatalf("unexpected 503 body: %v", errResp)
			}
		}
	}

	// Enabled in curation_finished.
	tracker.Apply("finish", state.CurationFinished)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/export/movies", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/x-ndjson" {
		t.Fatalf("expected application/x-ndjson, got %q", contentType)
	}
	lines := strings.Split(strings.TrimSpace(recorder.Body.String()), "\n")
	if len(lines) != 2 || strings.Contains(lines[0], `"released"`) {
		t.Fatalf("unexpected NDJSON movies output: %s", recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/export/ratings", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200 ratings export, got %d", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "user_email") {
		t.Fatalf("user_email must not appear in export ratings")
	}
}

func TestMongoErrorReturns503AndLogsJSON(t *testing.T) {
	var logBuf bytes.Buffer
	repo := &fakeCatalogRepo{
		listMoviesFn: func(_ context.Context, _ repository.ListMoviesFilter) (repository.MoviesPage, error) {
			return repository.MoviesPage{}, errors.New("server selection timeout")
		},
	}
	router := NewRouter(repo, state.NewTracker(), logging.New(&logBuf))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/movies", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", recorder.Code)
	}
	if recorder.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header")
	}
	var errResp map[string]map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &errResp)
	if errResp["error"]["code"] != ErrCodeDependencyUnavailable {
		t.Fatalf("expected dependency_unavailable, got %v", errResp)
	}

	var logEntry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logBuf.Bytes()), &logEntry); err != nil {
		t.Fatalf("expected JSON log line, got %q: %v", logBuf.String(), err)
	}
	if logEntry["service"] != "catalog-api" || logEntry["level"] != "error" {
		t.Fatalf("unexpected log entry: %v", logEntry)
	}
}

func TestRouterNotFoundMethodNotAllowedAndPanicRecovery(t *testing.T) {
	var logBuf bytes.Buffer
	repo := &fakeCatalogRepo{
		listMoviesFn: func(_ context.Context, _ repository.ListMoviesFilter) (repository.MoviesPage, error) {
			panic("boom")
		},
	}
	router := NewRouter(repo, state.NewTracker(), logging.New(&logBuf))

	// Unknown route -> JSON 404 not_found.
	rec404 := httptest.NewRecorder()
	router.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/v1/unknown", nil))
	if rec404.Code != http.StatusNotFound || !strings.Contains(rec404.Header().Get("Content-Type"), "application/json") ||
		!strings.Contains(rec404.Body.String(), `"not_found"`) {
		t.Fatalf("expected JSON 404 not_found, got %d ct=%q body=%s", rec404.Code, rec404.Header().Get("Content-Type"), rec404.Body.String())
	}

	// Unsupported HTTP method -> JSON 405 invalid_request with Allow: GET.
	rec405 := httptest.NewRecorder()
	router.ServeHTTP(rec405, httptest.NewRequest(http.MethodPost, "/v1/movies", nil))
	if rec405.Code != http.StatusMethodNotAllowed || rec405.Header().Get("Allow") != http.MethodGet ||
		!strings.Contains(rec405.Header().Get("Content-Type"), "application/json") ||
		!strings.Contains(rec405.Body.String(), `"invalid_request"`) {
		t.Fatalf("expected JSON 405 invalid_request Allow=GET, got %d allow=%q ct=%q body=%s", rec405.Code, rec405.Header().Get("Allow"), rec405.Header().Get("Content-Type"), rec405.Body.String())
	}

	// Handler panic -> JSON 500 internal_error and structured error log.
	rec500 := httptest.NewRecorder()
	router.ServeHTTP(rec500, httptest.NewRequest(http.MethodGet, "/v1/movies", nil))
	if rec500.Code != http.StatusInternalServerError || !strings.Contains(rec500.Body.String(), `"internal_error"`) {
		t.Fatalf("expected JSON 500 internal_error, got %d body=%s", rec500.Code, rec500.Body.String())
	}
	if !strings.Contains(logBuf.String(), "panic recovered in http handler") {
		t.Fatalf("expected panic recovery log, got %q", logBuf.String())
	}
}
