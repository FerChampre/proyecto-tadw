package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"dcic-flix26/backend/internal/clients"
	"dcic-flix26/backend/internal/messaging"
	"dcic-flix26/backend/internal/state"
	"dcic-flix26/backend/internal/users"
)

type fakeCatalogClient struct {
	listMoviesFn       func(ctx context.Context, query url.Values) (json.RawMessage, error)
	getMovieFn         func(ctx context.Context, movieID string) (json.RawMessage, error)
	movieExistsFn      func(ctx context.Context, movieID string) (bool, error)
	getMoviesByIDsFn   func(ctx context.Context, movieIDs []string) ([]clients.MovieSummary, error)
	listMovieReviewsFn func(ctx context.Context, movieID string, query url.Values) (json.RawMessage, error)
	listUserReviewsFn  func(ctx context.Context, userID string, query url.Values) (json.RawMessage, error)
}

func (f *fakeCatalogClient) ListMovies(ctx context.Context, query url.Values) (json.RawMessage, error) {
	if f.listMoviesFn != nil {
		return f.listMoviesFn(ctx, query)
	}
	return json.RawMessage(`{"items":[],"page":1,"page_size":24,"total":0}`), nil
}

func (f *fakeCatalogClient) GetMovie(ctx context.Context, movieID string) (json.RawMessage, error) {
	if f.getMovieFn != nil {
		return f.getMovieFn(ctx, movieID)
	}
	return json.RawMessage(`{"id":"` + movieID + `"}`), nil
}

func (f *fakeCatalogClient) MovieExists(ctx context.Context, movieID string) (bool, error) {
	if f.movieExistsFn != nil {
		return f.movieExistsFn(ctx, movieID)
	}
	return true, nil
}

func (f *fakeCatalogClient) GetMoviesByIDs(ctx context.Context, movieIDs []string) ([]clients.MovieSummary, error) {
	if f.getMoviesByIDsFn != nil {
		return f.getMoviesByIDsFn(ctx, movieIDs)
	}
	return []clients.MovieSummary{}, nil
}

func (f *fakeCatalogClient) ListMovieReviews(ctx context.Context, movieID string, query url.Values) (json.RawMessage, error) {
	if f.listMovieReviewsFn != nil {
		return f.listMovieReviewsFn(ctx, movieID, query)
	}
	return json.RawMessage(`{"items":[],"page":1,"page_size":24,"total":0}`), nil
}

func (f *fakeCatalogClient) ListUserReviews(ctx context.Context, userID string, query url.Values) (json.RawMessage, error) {
	if f.listUserReviewsFn != nil {
		return f.listUserReviewsFn(ctx, userID, query)
	}
	return json.RawMessage(`{"items":[],"page":1,"page_size":24,"total":0}`), nil
}

type fakeRecommenderClient struct {
	getUserRecsFn func(ctx context.Context, userID string, limit int) (clients.UserRecommendations, error)
	getSimilarFn  func(ctx context.Context, movieID string, limit int) (clients.SimilarMovies, error)
}

func (f *fakeRecommenderClient) GetUserRecommendations(ctx context.Context, userID string, limit int) (clients.UserRecommendations, error) {
	if f.getUserRecsFn != nil {
		return f.getUserRecsFn(ctx, userID, limit)
	}
	return clients.UserRecommendations{Strategy: "popular_fallback", Items: []clients.RecommendationItem{}}, nil
}

func (f *fakeRecommenderClient) GetSimilarMovies(ctx context.Context, movieID string, limit int) (clients.SimilarMovies, error) {
	if f.getSimilarFn != nil {
		return f.getSimilarFn(ctx, movieID, limit)
	}
	return clients.SimilarMovies{Items: []clients.RecommendationItem{}}, nil
}

type fakeAuditorClient struct {
	getSummaryFn func(ctx context.Context) (json.RawMessage, error)
	getRecordsFn func(ctx context.Context, query url.Values) (json.RawMessage, error)
}

func (f *fakeAuditorClient) GetSummary(ctx context.Context) (json.RawMessage, error) {
	if f.getSummaryFn != nil {
		return f.getSummaryFn(ctx)
	}
	return json.RawMessage(`{"total_records":0,"by_category":[],"last_record_at":null}`), nil
}

func (f *fakeAuditorClient) GetRecords(ctx context.Context, query url.Values) (json.RawMessage, error) {
	if f.getRecordsFn != nil {
		return f.getRecordsFn(ctx, query)
	}
	return json.RawMessage(`{"items":[],"page":1,"page_size":24,"total":0}`), nil
}

type fakePublisher struct {
	published []messaging.ReviewSubmittedEvent
	err       error
}

func (f *fakePublisher) PublishReviewSubmitted(_ context.Context, event messaging.ReviewSubmittedEvent) error {
	if f.err != nil {
		return f.err
	}
	f.published = append(f.published, event)
	return nil
}

func testUserStore(t *testing.T) *users.Store {
	t.Helper()
	store, err := users.NewStore([]users.Record{
		{UserID: "usr_0001", UserName: "Alice Example", UserEmail: "alice@example.com"},
		{UserID: "usr_0042", UserName: "Bob Example", UserEmail: "bob@example.com"},
	})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	return store
}

func newTestRouter(
	t *testing.T,
	tracker *state.Tracker,
	catalog clients.CatalogClient,
	recommender clients.RecommenderClient,
	auditor clients.AuditorClient,
	publisher messaging.ReviewSubmittedPublisher,
) http.Handler {
	t.Helper()
	if tracker == nil {
		tracker = state.NewTracker()
	}
	if catalog == nil {
		catalog = &fakeCatalogClient{}
	}
	if recommender == nil {
		recommender = &fakeRecommenderClient{}
	}
	if auditor == nil {
		auditor = &fakeAuditorClient{}
	}
	if publisher == nil {
		publisher = &fakePublisher{}
	}
	return NewRouter(Dependencies{
		StateTracker:      tracker,
		Users:             testUserStore(t),
		CatalogClient:     catalog,
		RecommenderClient: recommender,
		AuditorClient:     auditor,
		ReviewPublisher:   publisher,
		Logger:            slog.New(slog.NewJSONHandler(io.Discard, nil)),
	})
}

func TestHealthAndRoutingErrors(t *testing.T) {
	router := newTestRouter(t, nil, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("unexpected /health response: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
		t.Fatalf("expected 404 JSON not_found, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/movies", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
		t.Fatalf("expected 405 JSON with Allow=GET, got %d Allow=%q %s", rec.Code, rec.Header().Get("Allow"), rec.Body.String())
	}
}

func TestPanicRecoveryReturnsJSON500(t *testing.T) {
	catalog := &fakeCatalogClient{
		listMoviesFn: func(context.Context, url.Values) (json.RawMessage, error) {
			panic("boom")
		},
	}
	router := newTestRouter(t, nil, catalog, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/movies", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"internal_error"`) {
		t.Fatalf("expected 500 JSON internal_error, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestStatusUsersAndGenres(t *testing.T) {
	tracker := state.NewTracker()
	router := newTestRouter(t, tracker, nil, nil, nil, nil)

	checkStatus := func(wantState string, wantVote, wantRecs bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var body struct {
			State    string         `json:"state"`
			Features state.Features `json:"features"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal status: %v", err)
		}
		if body.State != wantState || body.Features.Vote != wantVote || body.Features.Recommendations != wantRecs {
			t.Fatalf("got %+v, want state=%s vote=%v recs=%v", body, wantState, wantVote, wantRecs)
		}
	}

	checkStatus("initializing", false, false)
	tracker.Apply("1", state.CurationStarted)
	checkStatus("curation_started", false, false)
	tracker.Apply("2", state.CurationFinished)
	checkStatus("curation_finished", true, false)
	tracker.Apply("3", state.Indexed)
	checkStatus("indexed", true, true)

	// /api/users must never expose user_email.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/users, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "user_email") || strings.Contains(rec.Body.String(), "alice@example.com") {
		t.Fatalf("user_email leaked in /api/users: %s", rec.Body.String())
	}

	// /api/genres returns 25 genres.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/genres", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/genres, got %d", rec.Code)
	}
	var genresResp struct {
		Items []string `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &genresResp); err != nil || len(genresResp.Items) != 25 {
		t.Fatalf("expected 25 genres, got %+v (err=%v)", genresResp, err)
	}
}

func TestCatalogMediationValidationAndIDSIgnored(t *testing.T) {
	var seenQuery url.Values
	catalog := &fakeCatalogClient{
		listMoviesFn: func(_ context.Context, query url.Values) (json.RawMessage, error) {
			seenQuery = query
			return json.RawMessage(`{"items":[],"page":1,"page_size":24,"total":0}`), nil
		},
		getMovieFn: func(context.Context, string) (json.RawMessage, error) {
			return nil, clients.ErrDependencyUnavailable
		},
	}
	router := newTestRouter(t, nil, catalog, nil, nil, nil)

	// ids must not be forwarded publicly; valid genre/q/page forwarded.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/movies?ids=573a13a4f29313caabd10527&genre=Drama&q=heat", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	if seenQuery.Has("ids") || seenQuery.Get("genre") != "Drama" || seenQuery.Get("q") != "heat" {
		t.Fatalf("unexpected forwarded query: %v", seenQuery)
	}

	// Invalid genre -> 400.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/movies?genre=Cyberpunk", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
		t.Fatalf("expected 400 on invalid genre, got %d %s", rec.Code, rec.Body.String())
	}

	// Invalid movie_id -> 400.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/movies/not-hex", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid movie_id, got %d", rec.Code)
	}

	// Upstream catalog unavailable -> 503 dependency_unavailable + Retry-After.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/movies/573a13a4f29313caabd10527", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"dependency_unavailable"`) {
		t.Fatalf("expected 503 dependency_unavailable, got %d %s", rec.Code, rec.Body.String())
	}

	// User reviews path validation: invalid format -> 400, valid format not in store -> 404.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/bad/reviews", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid user_id format, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0000/reviews", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
		t.Fatalf("expected 404 on usr_0000 in path, got %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0001/reviews?page=2&page_size=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid user reviews, got %d", rec.Code)
	}
}

func TestCreateMovieReviewLifecycleAndValidation(t *testing.T) {
	tracker := state.NewTracker()
	tracker.Apply("1", state.CurationStarted)
	publisher := &fakePublisher{}
	catalog := &fakeCatalogClient{
		movieExistsFn: func(_ context.Context, movieID string) (bool, error) {
			return movieID == "573a13a4f29313caabd10527", nil
		},
	}
	router := newTestRouter(t, tracker, catalog, nil, nil, publisher)

	const validMovieID = "573a13a4f29313caabd10527"

	// Blocked in curation_started -> 503 not_ready with state.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/movies/"+validMovieID+"/reviews", strings.NewReader(`{"user_id":"usr_0001","rating":5,"comment":"Great!"}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" ||
		!strings.Contains(rec.Body.String(), `"not_ready"`) || !strings.Contains(rec.Body.String(), `"curation_started"`) {
		t.Fatalf("expected 503 not_ready in curation_started, got %d %s", rec.Code, rec.Body.String())
	}

	// Enable votes at curation_finished.
	tracker.Apply("2", state.CurationFinished)

	invalidBodies := []struct {
		name string
		body string
	}{
		{"unknown user in body", `{"user_id":"usr_0000","rating":4,"comment":"ok"}`},
		{"string rating", `{"user_id":"usr_0001","rating":"4","comment":"ok"}`},
		{"float rating", `{"user_id":"usr_0001","rating":4.5,"comment":"ok"}`},
		{"bool rating", `{"user_id":"usr_0001","rating":true,"comment":"ok"}`},
		{"rating out of range", `{"user_id":"usr_0001","rating":6,"comment":"ok"}`},
		{"whitespace comment", `{"user_id":"usr_0001","rating":4,"comment":"   "}`},
		{"too long comment", `{"user_id":"usr_0001","rating":4,"comment":"` + strings.Repeat("a", 2001) + `"}`},
		{"trailing json", `{"user_id":"usr_0001","rating":4,"comment":"ok"} {}`},
	}
	for _, tc := range invalidBodies {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/movies/"+validMovieID+"/reviews", strings.NewReader(tc.body))
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
				t.Fatalf("%s: expected 400 invalid_request, got %d %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
	if len(publisher.published) != 0 {
		t.Fatalf("expected 0 published messages after invalid requests")
	}

	// Non-existent movie -> 404.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/movies/573a13a4f29313caabd99999/reviews", strings.NewReader(`{"user_id":"usr_0001","rating":5,"comment":"Nice"}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing movie, got %d %s", rec.Code, rec.Body.String())
	}

	// Valid submission -> 202 with message_id, enriched with user_name & user_email.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/movies/"+validMovieID+"/reviews", strings.NewReader(`{"user_id":"usr_0042","rating":5,"comment":"  Loved it!  "}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d %s", rec.Code, rec.Body.String())
	}
	var resp createReviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.MessageID == "" {
		t.Fatalf("expected message_id in 202 body, got %s", rec.Body.String())
	}
	if len(publisher.published) != 1 {
		t.Fatalf("expected 1 published event, got %d", len(publisher.published))
	}
	ev := publisher.published[0]
	if ev.UserID != "usr_0042" || ev.UserName != "Bob Example" || ev.UserEmail != "bob@example.com" || ev.Comment != "Loved it!" || ev.Rating != 5 {
		t.Fatalf("unexpected published event: %+v", ev)
	}

	// Broker failure -> 503 dependency_unavailable.
	publisher.err = context.DeadlineExceeded
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/movies/"+validMovieID+"/reviews", strings.NewReader(`{"user_id":"usr_0042","rating":5,"comment":"Again"}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"dependency_unavailable"`) {
		t.Fatalf("expected 503 dependency_unavailable on broker failure, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestRecommendationsAndSimilar(t *testing.T) {
	tracker := state.NewTracker()
	tracker.Apply("1", state.CurationFinished)

	var catalogCalled bool
	catalog := &fakeCatalogClient{
		getMoviesByIDsFn: func(_ context.Context, ids []string) ([]clients.MovieSummary, error) {
			catalogCalled = true
			rating := 8.1
			// Return out of order and omit m3 to test ordering + missing omission.
			return []clients.MovieSummary{
				{ID: "m1", Title: "First", Genres: []string{"Drama"}, IMDB: clients.MovieSummaryIMDB{Rating: &rating}},
				{ID: "m2", Title: "Second", Genres: []string{"Action"}, IMDB: clients.MovieSummaryIMDB{Rating: &rating}},
			}, nil
		},
	}
	recommender := &fakeRecommenderClient{
		getUserRecsFn: func(_ context.Context, userID string, limit int) (clients.UserRecommendations, error) {
			if userID == "usr_0042" {
				return clients.UserRecommendations{Strategy: "popular_fallback", Items: []clients.RecommendationItem{}}, nil
			}
			return clients.UserRecommendations{
				Strategy: "personalized",
				Items: []clients.RecommendationItem{
					{MovieID: "m2", Score: 0.95},
					{MovieID: "m3", Score: 0.90},
					{MovieID: "m1", Score: 0.80},
				},
			}, nil
		},
		getSimilarFn: func(_ context.Context, movieID string, limit int) (clients.SimilarMovies, error) {
			if movieID == "573a13a4f29313caabd99999" {
				return clients.SimilarMovies{}, clients.ErrNotFound
			}
			return clients.SimilarMovies{}, clients.ErrDependencyUnavailable
		},
	}
	router := newTestRouter(t, tracker, catalog, recommender, nil, nil)

	// Blocked in curation_finished -> 503 not_ready.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0001/recommendations", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"not_ready"`) {
		t.Fatalf("expected 503 not_ready in curation_finished, got %d %s", rec.Code, rec.Body.String())
	}

	// Transition to indexed.
	tracker.Apply("2", state.Indexed)

	// Hydrated recommendations preserve order [m2, m1] and omit missing m3.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0001/recommendations?limit=5", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	var recBody userRecommendationsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &recBody); err != nil {
		t.Fatalf("unmarshal recommendations: %v", err)
	}
	if recBody.Strategy != "personalized" || len(recBody.Items) != 2 || recBody.Items[0].ID != "m2" || recBody.Items[0].Score != 0.95 || recBody.Items[1].ID != "m1" {
		t.Fatalf("unexpected hydrated recommendations: %+v", recBody)
	}

	// Empty recommendations must skip catalog-api call.
	catalogCalled = false
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0042/recommendations", nil))
	if rec.Code != http.StatusOK || catalogCalled {
		t.Fatalf("expected 200 without calling catalog-api, code=%d catalogCalled=%v", rec.Code, catalogCalled)
	}
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("expected empty JSON array items:[], got %s", rec.Body.String())
	}

	// Similar: 404 forwarded, 503 translated to dependency_unavailable (never not_ready).
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/movies/573a13a4f29313caabd99999/similar", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/movies/573a13a4f29313caabd10527/similar", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"dependency_unavailable"`) {
		t.Fatalf("expected 503 dependency_unavailable, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestAuditProxy(t *testing.T) {
	auditor := &fakeAuditorClient{
		getRecordsFn: func(_ context.Context, query url.Values) (json.RawMessage, error) {
			if query.Get("page") == "0" {
				return nil, &clients.BadRequestError{Body: json.RawMessage(`{"error":{"code":"invalid_request","message":"bad page","details":{"field":"page"}}}`)}
			}
			return json.RawMessage(`{"items":[],"page":1,"page_size":24,"total":0}`), nil
		},
	}
	router := newTestRouter(t, nil, nil, nil, auditor, nil)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/audit/summary", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"total_records":0`)) {
		t.Fatalf("unexpected /api/audit/summary: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/audit/records?page=0", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
		t.Fatalf("expected 400 forwarded from auditor, got %d %s", rec.Code, rec.Body.String())
	}
}
