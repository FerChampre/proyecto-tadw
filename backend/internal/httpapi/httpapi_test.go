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
	"slices"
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

type fakeTranslatorClient struct {
	translateFn func(ctx context.Context, targetLang string, items []clients.TranslateItem) ([]clients.TranslateResult, error)
}

func (f *fakeTranslatorClient) Translate(ctx context.Context, targetLang string, items []clients.TranslateItem) ([]clients.TranslateResult, error) {
	if f.translateFn != nil {
		return f.translateFn(ctx, targetLang, items)
	}
	out := make([]clients.TranslateResult, len(items))
	for i, it := range items {
		txt := "[" + targetLang + "] " + it.Text
		out[i] = clients.TranslateResult{ID: it.ID, Text: &txt}
	}
	return out, nil
}

func (f *fakePublisher) PublishReviewSubmitted(_ context.Context, event messaging.ReviewSubmittedEvent) error {
	if f.err != nil {
		return f.err
	}
	f.published = append(f.published, event)
	return nil
}

type fakeChatbotClient struct {
	chatFn func(ctx context.Context, req clients.ChatbotRequest) (clients.ChatbotResponse, error)
}

func (f *fakeChatbotClient) Chat(ctx context.Context, req clients.ChatbotRequest) (clients.ChatbotResponse, error) {
	if f.chatFn != nil {
		return f.chatFn(ctx, req)
	}
	return clients.ChatbotResponse{
		Reply:  "Grounded movie reply",
		Movies: []clients.MovieSummary{},
	}, nil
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
	return newTestRouterWithTranslator(t, tracker, catalog, recommender, auditor, &fakeTranslatorClient{}, publisher)
}

func newTestRouterWithTranslator(
	t *testing.T,
	tracker *state.Tracker,
	catalog clients.CatalogClient,
	recommender clients.RecommenderClient,
	auditor clients.AuditorClient,
	translator clients.TranslatorClient,
	publisher messaging.ReviewSubmittedPublisher,
) http.Handler {
	t.Helper()
	return newTestRouterWithChatbot(t, tracker, catalog, recommender, auditor, translator, &fakeChatbotClient{}, publisher)
}

func newTestRouterWithChatbot(
	t *testing.T,
	tracker *state.Tracker,
	catalog clients.CatalogClient,
	recommender clients.RecommenderClient,
	auditor clients.AuditorClient,
	translator clients.TranslatorClient,
	chatbot clients.ChatbotClient,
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
	if translator == nil {
		translator = &fakeTranslatorClient{}
	}
	if chatbot == nil {
		chatbot = &fakeChatbotClient{}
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
		TranslatorClient:  translator,
		ChatbotClient:     chatbot,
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

	checkStatus := func(wantState string, wantVote, wantRecs, wantChat bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if rec.Header().Get("Vary") != "" {
			t.Fatalf("/api/status must not set Vary header, got %q", rec.Header().Get("Vary"))
		}
		if strings.Contains(rec.Body.String(), `"translate"`) {
			t.Fatalf("/api/status must not expose features.translate: %s", rec.Body.String())
		}
		var body struct {
			State    string         `json:"state"`
			Features state.Features `json:"features"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal status: %v", err)
		}
		if body.State != wantState || body.Features.Vote != wantVote || body.Features.Recommendations != wantRecs || body.Features.Chat != wantChat {
			t.Fatalf("got %+v, want state=%s vote=%v recs=%v chat=%v", body, wantState, wantVote, wantRecs, wantChat)
		}
	}

	checkStatus("initializing", false, false, false)
	tracker.Apply("1", state.CurationStarted)
	checkStatus("curation_started", false, false, false)
	tracker.Apply("2", state.CurationFinished)
	checkStatus("curation_finished", true, false, false)
	tracker.Apply("3", state.Indexed)
	checkStatus("indexed", true, true, true)

	// /api/users must never expose user_email.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/users, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "user_email") || strings.Contains(rec.Body.String(), "alice@example.com") {
		t.Fatalf("user_email leaked in /api/users: %s", rec.Body.String())
	}

	// /api/genres returns 25 {value, label} objects with Vary: Cookie.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/genres", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Vary") != "Cookie" {
		t.Fatalf("expected 200 and Vary=Cookie on /api/genres, got code=%d vary=%q", rec.Code, rec.Header().Get("Vary"))
	}
	var genresResp struct {
		Items []struct {
			Value string `json:"value"`
			Label string `json:"label"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &genresResp); err != nil || len(genresResp.Items) != 25 {
		t.Fatalf("expected 25 genres, got %+v (err=%v)", genresResp, err)
	}
	if genresResp.Items[0].Value != "Action" || genresResp.Items[0].Label != "Action" {
		t.Fatalf("expected English fallback label, got %+v", genresResp.Items[0])
	}

	reqEsGenres := httptest.NewRequest(http.MethodGet, "/api/genres", nil)
	reqEsGenres.AddCookie(&http.Cookie{Name: "lang", Value: "es"})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqEsGenres)
	if rec.Code != http.StatusOK || rec.Header().Get("Vary") != "Cookie" {
		t.Fatalf("expected 200 and Vary=Cookie on /api/genres (lang=es), got %d vary=%q", rec.Code, rec.Header().Get("Vary"))
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &genresResp); err != nil || len(genresResp.Items) != 25 {
		t.Fatalf("expected 25 es genres, got %+v err=%v", genresResp, err)
	}
	var sciFiLabel string
	for _, item := range genresResp.Items {
		if item.Value == "Sci-Fi" {
			sciFiLabel = item.Label
		}
	}
	if genresResp.Items[0].Value != "Action" || genresResp.Items[0].Label != "Acción" || sciFiLabel != "Ciencia ficción" {
		t.Fatalf("unexpected Spanish genre labels: first=%+v sciFi=%q", genresResp.Items[0], sciFiLabel)
	}

	reqUnknownGenres := httptest.NewRequest(http.MethodGet, "/api/genres", nil)
	reqUnknownGenres.AddCookie(&http.Cookie{Name: "lang", Value: "jp"})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqUnknownGenres)
	if rec.Code != http.StatusOK || rec.Header().Get("Vary") != "Cookie" {
		t.Fatalf("expected 200 and Vary=Cookie on /api/genres (unknown), got %d vary=%q", rec.Code, rec.Header().Get("Vary"))
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &genresResp)
	if genresResp.Items[0].Label != "Action" {
		t.Fatalf("expected English fallback label on unknown cookie, got %+v", genresResp.Items[0])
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

func newRequestWithLangCookies(method, path string, langs ...string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	for _, lang := range langs {
		req.AddCookie(&http.Cookie{Name: "lang", Value: lang})
	}
	return req
}

func TestCookieLanguageMovieAndReviewsTranslation(t *testing.T) {
	const movieID = "573a13a4f29313caabd10527"
	movieJSON := `{
		"id": "` + movieID + `",
		"title": "The Matrix",
		"year": 1999,
		"directors": ["Lana Wachowski", "Lilly Wachowski"],
		"cast": ["Keanu Reeves", "Laurence Fishburne", "Keanu Reeves"],
		"plot": "A hacker learns the truth.",
		"fullplot": "Thomas Anderson discovers the Matrix.",
		"imdb": {"rating": 8.7, "votes": 1000}
	}`
	reviewsJSON := `{
		"items": [
			{"id": "r1", "movie_id": "` + movieID + `", "user_id": "usr_0001", "user_name": "Alice", "rating": 5, "rating_source": "user", "comment": "Amazing movie!", "date": "2026-01-01T00:00:00Z"},
			{"id": "r2", "movie_id": "` + movieID + `", "user_id": "usr_0042", "user_name": "Bob", "rating": 4, "rating_source": null, "comment": null, "date": "2026-01-02T00:00:00Z"}
		],
		"page": 1,
		"page_size": 24,
		"total": 2
	}`

	var translatorCalls int
	var lastItems []clients.TranslateItem
	translator := &fakeTranslatorClient{
		translateFn: func(_ context.Context, targetLang string, items []clients.TranslateItem) ([]clients.TranslateResult, error) {
			translatorCalls++
			lastItems = append([]clients.TranslateItem(nil), items...)
			out := make([]clients.TranslateResult, len(items))
			for i, it := range items {
				txt := "[" + targetLang + "] " + it.Text
				out[i] = clients.TranslateResult{ID: it.ID, Text: &txt}
			}
			return out, nil
		},
	}

	catalog := &fakeCatalogClient{
		getMovieFn: func(context.Context, string) (json.RawMessage, error) {
			return json.RawMessage(movieJSON), nil
		},
		listMovieReviewsFn: func(context.Context, string, url.Values) (json.RawMessage, error) {
			return json.RawMessage(reviewsJSON), nil
		},
		listUserReviewsFn: func(context.Context, string, url.Values) (json.RawMessage, error) {
			return json.RawMessage(reviewsJSON), nil
		},
	}

	tracker := state.NewTracker()
	router := newTestRouterWithTranslator(t, tracker, catalog, nil, nil, translator, nil)

	// 1. Old /api/languages and prefixed /api/es/... routes no longer exist -> 404 not_found.
	for _, removedPath := range []string{"/api/languages", "/api/es/movies/" + movieID, "/api/es/movies/" + movieID + "/reviews", "/api/es/users/usr_0001/reviews"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, removedPath, nil))
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
			t.Fatalf("expected 404 not_found on %s, got %d %s", removedPath, rec.Code, rec.Body.String())
		}
	}

	// 2. Cold start (initializing/curation_started) with Cookie lang=es -> Content-Language: en, Vary: Cookie, 0 translator calls.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID, "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || rec.Header().Get("Vary") != "Cookie" || translatorCalls != 0 {
		t.Fatalf("cold start expected Content-Language=en & Vary=Cookie without translator call: code=%d lang=%q vary=%q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), translatorCalls)
	}
	if !strings.Contains(rec.Body.String(), "A hacker learns the truth.") {
		t.Fatalf("expected original english plot, got %s", rec.Body.String())
	}

	// Enable translation via curation_finished.
	tracker.Apply("m1", state.CurationFinished)

	// 3. Without cookie or with non-"es" cookies -> silent 200 fallback Content-Language: en, Vary: Cookie, 0 translator calls.
	for _, tc := range []struct {
		name    string
		cookies []string
	}{
		{"no cookie", nil},
		{"lang=en", []string{"en"}},
		{"lang=pt", []string{"pt"}},
		{"lang=de", []string{"de"}},
		{"lang=ES", []string{"ES"}},
		{"lang empty", []string{""}},
		{"first cookie en wins over es", []string{"en", "es"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID, tc.cookies...))
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || rec.Header().Get("Vary") != "Cookie" || translatorCalls != 0 {
				t.Fatalf("%s expected 200 Content-Language=en Vary=Cookie calls=0, got code=%d lang=%q vary=%q calls=%d", tc.name, rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), translatorCalls)
			}
		})
	}

	// 4. First cookie lang=es (even if followed by lang=en) translates plot + fullplot, preserves title & preserve_terms.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID, "es", "en"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" || rec.Header().Get("Vary") != "Cookie" || translatorCalls != 1 {
		t.Fatalf("expected Content-Language=es, Vary=Cookie and 1 translator call, got %d %q %q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), translatorCalls)
	}
	var movieOut map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &movieOut)
	if movieOut["title"] != "The Matrix" || movieOut["plot"] != "[es] A hacker learns the truth." || movieOut["fullplot"] != "[es] Thomas Anderson discovers the Matrix." {
		t.Fatalf("unexpected translated movieOut: %+v", movieOut)
	}
	if len(lastItems) != 2 || len(lastItems[0].PreserveTerms) != 5 { // title + 2 directors + 2 unique cast
		t.Fatalf("unexpected preserve_terms: %+v", lastItems)
	}

	// 5. Movie reviews & user reviews with Cookie lang=es translate non-null comments, preserve nulls, and never leak user_email.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID+"/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" || rec.Header().Get("Vary") != "Cookie" || translatorCalls != 2 {
		t.Fatalf("movie reviews code=%d lang=%q vary=%q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), translatorCalls)
	}
	if !strings.Contains(rec.Body.String(), "[es] Amazing movie!") || !strings.Contains(rec.Body.String(), `"comment":null`) || strings.Contains(rec.Body.String(), "user_email") {
		t.Fatalf("unexpected translated reviews body: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/users/usr_0001/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" || rec.Header().Get("Vary") != "Cookie" || translatorCalls != 3 {
		t.Fatalf("user reviews code=%d lang=%q vary=%q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), translatorCalls)
	}
	if !strings.Contains(rec.Body.String(), "[es] Amazing movie!") {
		t.Fatalf("unexpected translated user reviews body: %s", rec.Body.String())
	}

	// 6. Cookie-independent routes accept Cookie: lang=es without setting Vary: Cookie.
	for _, req := range []*http.Request{
		newRequestWithLangCookies(http.MethodGet, "/api/movies", "es"),
		newRequestWithLangCookies(http.MethodGet, "/api/users", "es"),
		newRequestWithLangCookies(http.MethodGet, "/api/status", "es"),
		func() *http.Request {
			r := httptest.NewRequest(http.MethodPost, "/api/movies/"+movieID+"/reviews", strings.NewReader(`{"user_id":"usr_0001","rating":5,"comment":"Buena"}`))
			r.AddCookie(&http.Cookie{Name: "lang", Value: "es"})
			return r
		}(),
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code >= 400 || rec.Header().Get("Vary") != "" {
			t.Fatalf("%s %s with cookie expected <400 without Vary header, got %d vary=%q body=%s", req.Method, req.URL.Path, rec.Code, rec.Header().Get("Vary"), rec.Body.String())
		}
	}
}

func TestTranslationEmptyBypassPartialAndFallbackToEnglish(t *testing.T) {
	const movieID = "573a13a4f29313caabd10527"
	tracker := state.NewTracker()
	tracker.Apply("m1", state.CurationFinished)

	var calls int
	translator := &fakeTranslatorClient{
		translateFn: func(_ context.Context, _ string, items []clients.TranslateItem) ([]clients.TranslateResult, error) {
			calls++
			// Simulate partial failure: first succeeds, second has invalid_output.
			okTxt := "Reseña traducida"
			errTxt := "invalid_output"
			return []clients.TranslateResult{
				{ID: items[0].ID, Text: &okTxt},
				{ID: items[1].ID, Text: nil, Error: &errTxt},
			}, nil
		},
	}

	catalog := &fakeCatalogClient{
		getMovieFn: func(context.Context, string) (json.RawMessage, error) {
			return json.RawMessage(`{"id":"` + movieID + `","title":"Silent","plot":null,"fullplot":null}`), nil
		},
		listMovieReviewsFn: func(context.Context, string, url.Values) (json.RawMessage, error) {
			return json.RawMessage(`{
				"items":[
					{"id":"r1","comment":"First comment"},
					{"id":"r2","comment":"Second comment"}
				],
				"page":1,"page_size":24,"total":2
			}`), nil
		},
	}

	router := newTestRouterWithTranslator(t, tracker, catalog, nil, nil, translator, nil)

	// 1. Movie without translatable text skips translator and returns Content-Language: es + Vary: Cookie.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID, "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" || rec.Header().Get("Vary") != "Cookie" || calls != 0 {
		t.Fatalf("expected skip with Content-Language=es & Vary=Cookie, got code=%d lang=%q vary=%q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), calls)
	}

	// 2. Partial failure keeps what was translated: the failed item stays in english and
	// Content-Language lists both languages (05 §1.1).
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID+"/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es, en" || rec.Header().Get("Vary") != "Cookie" || calls != 1 {
		t.Fatalf("partial failure expected 200 Content-Language=\"es, en\" Vary=Cookie: code=%d lang=%q vary=%q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), calls)
	}
	var partialPage struct {
		Items []struct {
			ID      string  `json:"id"`
			Comment *string `json:"comment"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &partialPage); err != nil {
		t.Fatal(err)
	}
	if len(partialPage.Items) != 2 || partialPage.Total != 2 ||
		partialPage.Items[0].Comment == nil || *partialPage.Items[0].Comment != "Reseña traducida" ||
		partialPage.Items[1].Comment == nil || *partialPage.Items[1].Comment != "Second comment" {
		t.Fatalf("expected first review translated and second original, got %s", rec.Body.String())
	}

	// 2b. Every item with an error: nothing to show translated -> original english + Content-Language: en.
	allFailTranslator := &fakeTranslatorClient{
		translateFn: func(_ context.Context, _ string, items []clients.TranslateItem) ([]clients.TranslateResult, error) {
			out := make([]clients.TranslateResult, len(items))
			for i, it := range items {
				code := "unavailable"
				out[i] = clients.TranslateResult{ID: it.ID, Error: &code}
			}
			return out, nil
		},
	}
	routerAllFail := newTestRouterWithTranslator(t, tracker, catalog, nil, nil, allFailTranslator, nil)
	rec = httptest.NewRecorder()
	routerAllFail.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID+"/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || !strings.Contains(rec.Body.String(), "First comment") || !strings.Contains(rec.Body.String(), "Second comment") {
		t.Fatalf("all items failed expected 200 Content-Language=en with originals: code=%d lang=%q body=%s", rec.Code, rec.Header().Get("Content-Language"), rec.Body.String())
	}

	// 2c. Items whose IDs were not requested are ignored; a blank translation counts as failed.
	oddTranslator := &fakeTranslatorClient{
		translateFn: func(_ context.Context, _ string, items []clients.TranslateItem) ([]clients.TranslateResult, error) {
			blank := "   "
			bogus := "Intruso"
			return []clients.TranslateResult{
				{ID: items[0].ID, Text: &blank},
				{ID: "not-requested", Text: &bogus},
			}, nil
		},
	}
	routerOdd := newTestRouterWithTranslator(t, tracker, catalog, nil, nil, oddTranslator, nil)
	rec = httptest.NewRecorder()
	routerOdd.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID+"/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || strings.Contains(rec.Body.String(), "Intruso") || !strings.Contains(rec.Body.String(), "First comment") {
		t.Fatalf("blank/unrequested items expected Content-Language=en with originals: code=%d lang=%q body=%s", rec.Code, rec.Header().Get("Content-Language"), rec.Body.String())
	}

	// 3. Translator network/503 error also returns 200 Content-Language: en + Vary: Cookie cleanly.
	errTranslator := &fakeTranslatorClient{
		translateFn: func(context.Context, string, []clients.TranslateItem) ([]clients.TranslateResult, error) {
			return nil, clients.ErrDependencyUnavailable
		},
	}
	routerErr := newTestRouterWithTranslator(t, tracker, catalog, nil, nil, errTranslator, nil)
	rec = httptest.NewRecorder()
	routerErr.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID+"/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || rec.Header().Get("Vary") != "Cookie" || !strings.Contains(rec.Body.String(), "Second comment") {
		t.Fatalf("translator error expected 200 Content-Language=en Vary=Cookie: code=%d lang=%q vary=%q body=%s", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), rec.Body.String())
	}
}

func TestUserReviewsBFFHydrationAndEdgeCases(t *testing.T) {
	const (
		m1      = "573a13a4f29313caabd10527"
		mOrphan = "573a13a4f29313caabd99999"
	)
	posterURL := "https://example.com/matrix.jpg"
	year := 1999
	rating := 8.7

	userReviewsJSON := `{
		"items": [
			{"id": "r1", "movie_id": "` + m1 + `", "user_id": "usr_0042", "user_name": "Isabella", "rating": 5, "rating_source": "user", "comment": "Masterpiece", "date": "2026-01-03T00:00:00Z"},
			{"id": "r2", "movie_id": "` + m1 + `", "user_id": "usr_0042", "user_name": "Isabella", "rating": 4, "rating_source": null, "comment": null, "date": "2026-01-02T00:00:00Z"},
			{"id": "r3", "movie_id": "` + mOrphan + `", "user_id": "usr_0042", "user_name": "Isabella", "rating": 3, "rating_source": null, "comment": "Deleted movie", "date": "2026-01-01T00:00:00Z"},
			{"id": "r4", "movie_id": "", "user_id": "usr_0042", "user_name": "Isabella", "rating": null, "rating_source": null, "comment": "Empty movie id", "date": null},
			{"id": "r5", "movie_id": "bad-id", "user_id": "usr_0042", "user_name": "Isabella", "rating": 2, "rating_source": "llm", "comment": "Bad movie id", "date": null}
		],
		"page": 1,
		"page_size": 10,
		"total": 5
	}`
	movieReviewsJSON := `{
		"items": [
			{"id": "mr1", "movie_id": "` + m1 + `", "user_id": "usr_0001", "user_name": "Nathan", "rating": 5, "rating_source": "user", "comment": "Great", "date": "2026-01-01T00:00:00Z"}
		],
		"page": 1,
		"page_size": 10,
		"total": 1
	}`

	var (
		batchCalls       int
		lastBatchIDs     []string
		translatorCalls  int
		lastTransItems   []clients.TranslateItem
		failBatchLookup  bool
		failTranslator   bool
		emptyPageMode    bool
		onlyInvalidIDs   bool
		tracker          = state.NewTracker()
		catalog          *fakeCatalogClient
		translatorClient *fakeTranslatorClient
	)

	catalog = &fakeCatalogClient{
		listUserReviewsFn: func(context.Context, string, url.Values) (json.RawMessage, error) {
			if emptyPageMode {
				return json.RawMessage(`{"items":[],"page":1,"page_size":10,"total":0}`), nil
			}
			if onlyInvalidIDs {
				return json.RawMessage(`{"items":[{"id":"r_inv","movie_id":"not-hex","user_id":"usr_0042","user_name":"Isabella","rating":3,"rating_source":null,"comment":"Dirty","date":null}],"page":1,"page_size":10,"total":1}`), nil
			}
			return json.RawMessage(userReviewsJSON), nil
		},
		listMovieReviewsFn: func(context.Context, string, url.Values) (json.RawMessage, error) {
			return json.RawMessage(movieReviewsJSON), nil
		},
		getMoviesByIDsFn: func(_ context.Context, movieIDs []string) ([]clients.MovieSummary, error) {
			batchCalls++
			lastBatchIDs = append([]string(nil), movieIDs...)
			if failBatchLookup {
				return nil, clients.ErrDependencyUnavailable
			}
			return []clients.MovieSummary{
				{
					ID:     m1,
					Title:  "The Matrix",
					Year:   &year,
					Genres: nil, // Verify nil genres are normalized to []
					Poster: &posterURL,
					IMDB:   clients.MovieSummaryIMDB{Rating: &rating},
				},
			}, nil
		},
	}

	translatorClient = &fakeTranslatorClient{
		translateFn: func(_ context.Context, targetLang string, items []clients.TranslateItem) ([]clients.TranslateResult, error) {
			translatorCalls++
			lastTransItems = append([]clients.TranslateItem(nil), items...)
			if failTranslator {
				return nil, clients.ErrDependencyUnavailable
			}
			out := make([]clients.TranslateResult, len(items))
			for i, it := range items {
				txt := "[" + targetLang + "] " + it.Text
				out[i] = clients.TranslateResult{ID: it.ID, Text: &txt}
			}
			return out, nil
		},
	}

	router := newTestRouterWithTranslator(t, tracker, catalog, nil, nil, translatorClient, nil)

	assertHydratedItems := func(t *testing.T, body []byte, wantComment0 string) {
		t.Helper()
		if strings.Contains(string(body), "user_email") {
			t.Fatalf("unexpected user_email leak: %s", string(body))
		}
		var resp struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			t.Fatalf("decode response failed: %v", err)
		}
		if len(resp.Items) != 5 {
			t.Fatalf("expected 5 items, got %d", len(resp.Items))
		}
		if resp.Items[0]["comment"] != wantComment0 {
			t.Fatalf("expected item[0] comment=%q, got %#v", wantComment0, resp.Items[0]["comment"])
		}
		for _, idx := range []int{0, 1} {
			rawMovie, exists := resp.Items[idx]["movie"]
			movieMap, ok := rawMovie.(map[string]any)
			if !exists || !ok {
				t.Fatalf("expected item[%d].movie object, got %#v", idx, rawMovie)
			}
			if movieMap["id"] != m1 || movieMap["title"] != "The Matrix" {
				t.Fatalf("unexpected movie metadata at item[%d]: %+v", idx, movieMap)
			}
			genresVal, ok := movieMap["genres"].([]any)
			if !ok || genresVal == nil {
				t.Fatalf("expected non-null empty genres array at item[%d], got %#v", idx, movieMap["genres"])
			}
		}
		for _, idx := range []int{2, 3, 4} {
			val, exists := resp.Items[idx]["movie"]
			if !exists || val != nil {
				t.Fatalf("expected explicit movie=null at item[%d], exists=%v val=%#v", idx, exists, val)
			}
		}
	}

	// 1. Default English: single batch call with deduplicated valid hex IDs only.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0042/reviews?page=1&page_size=10", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || rec.Header().Get("Vary") != "Cookie" {
		t.Fatalf("unexpected headers: code=%d lang=%q vary=%q", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"))
	}
	if batchCalls != 1 || !slices.Equal(lastBatchIDs, []string{m1, mOrphan}) {
		t.Fatalf("expected 1 batch call with [%s %s], got calls=%d ids=%v", m1, mOrphan, batchCalls, lastBatchIDs)
	}
	if translatorCalls != 0 {
		t.Fatalf("expected 0 translator calls in English, got %d", translatorCalls)
	}
	assertHydratedItems(t, rec.Body.Bytes(), "Masterpiece")

	// 2. Cold Start (curation_started) + Cookie lang=es -> Content-Language: en, movie hydrated, 0 translator calls.
	tracker.Apply("m1", state.CurationStarted)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/users/usr_0042/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || rec.Header().Get("Vary") != "Cookie" || translatorCalls != 0 {
		t.Fatalf("cold start expected Content-Language=en Vary=Cookie calls=0: code=%d lang=%q vary=%q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), translatorCalls)
	}
	assertHydratedItems(t, rec.Body.Bytes(), "Masterpiece")

	// 3. Indexed + Cookie lang=es -> translates only non-null comments with empty PreserveTerms, movie kept verbatim.
	tracker.Apply("m2", state.CurationFinished)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/users/usr_0042/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" || rec.Header().Get("Vary") != "Cookie" || translatorCalls != 1 {
		t.Fatalf("spanish expected 200 Content-Language=es Vary=Cookie calls=1: code=%d lang=%q vary=%q calls=%d", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"), translatorCalls)
	}
	if len(lastTransItems) != 4 {
		t.Fatalf("expected 4 non-null comments sent to translator, got %d: %+v", len(lastTransItems), lastTransItems)
	}
	for _, item := range lastTransItems {
		if len(item.PreserveTerms) != 0 {
			t.Fatalf("expected empty preserve_terms on review comment, got %+v", item.PreserveTerms)
		}
	}
	assertHydratedItems(t, rec.Body.Bytes(), "[es] Masterpiece")

	// 4. Translator unavailable under lang=es -> fallbackEnglish preserves hydrated movie metadata.
	failTranslator = true
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/users/usr_0042/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "en" || rec.Header().Get("Vary") != "Cookie" {
		t.Fatalf("translator fallback expected 200 Content-Language=en Vary=Cookie, got code=%d lang=%q vary=%q", rec.Code, rec.Header().Get("Content-Language"), rec.Header().Get("Vary"))
	}
	assertHydratedItems(t, rec.Body.Bytes(), "Masterpiece")
	failTranslator = false

	// 5. GET /api/movies/{movie_id}/reviews MUST remain PublicReview without "movie" and make 0 batch calls.
	prevBatchCalls := batchCalls
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+m1+"/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" || batchCalls != prevBatchCalls {
		t.Fatalf("movie reviews expected 200 lang=es and 0 batch calls, got code=%d lang=%q batchDelta=%d", rec.Code, rec.Header().Get("Content-Language"), batchCalls-prevBatchCalls)
	}
	var movieReviewsResp struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &movieReviewsResp); err != nil {
		t.Fatalf("decode movie reviews failed: %v", err)
	}
	if _, hasMovie := movieReviewsResp.Items[0]["movie"]; hasMovie {
		t.Fatalf("GET /api/movies/{id}/reviews must not include movie field: %+v", movieReviewsResp.Items[0])
	}

	// 6. Empty page and invalid-only movie_ids skip GetMoviesByIDs cleanly.
	emptyPageMode = true
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/users/usr_0042/reviews", "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" || batchCalls != prevBatchCalls {
		t.Fatalf("empty page expected 200 lang=es and 0 batch calls, got code=%d lang=%q batchDelta=%d", rec.Code, rec.Header().Get("Content-Language"), batchCalls-prevBatchCalls)
	}
	emptyPageMode = false

	onlyInvalidIDs = true
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0042/reviews", nil))
	if rec.Code != http.StatusOK || batchCalls != prevBatchCalls {
		t.Fatalf("invalid-only page expected 200 and 0 batch calls, got code=%d batchDelta=%d", rec.Code, batchCalls-prevBatchCalls)
	}
	var invResp struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &invResp)
	if val, exists := invResp.Items[0]["movie"]; !exists || val != nil {
		t.Fatalf("expected explicit movie=null for dirty movie_id, exists=%v val=%#v", exists, val)
	}
	onlyInvalidIDs = false

	// 7. Upstream catalog-api failure during batch hydration -> 503 dependency_unavailable + Retry-After.
	failBatchLookup = true
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/usr_0042/reviews", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"dependency_unavailable"`) {
		t.Fatalf("expected 503 dependency_unavailable on batch lookup error, got %d retry=%q body=%s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
}

func TestChatEndpointContractsAndStatusSchemaUnchanged(t *testing.T) {
	tracker := state.NewTracker()
	var seenReq clients.ChatbotRequest
	var failChatbot bool
	chatbot := &fakeChatbotClient{
		chatFn: func(_ context.Context, req clients.ChatbotRequest) (clients.ChatbotResponse, error) {
			seenReq = req
			if failChatbot {
				return clients.ChatbotResponse{}, clients.ErrDependencyUnavailable
			}
			return clients.ChatbotResponse{
				Reply: "Te recomiendo Inception.",
				Movies: []clients.MovieSummary{
					{ID: "507f1f77bcf86cd799439011", Title: "Inception", Genres: []string{"Sci-Fi"}},
				},
			}, nil
		},
	}
	router := newTestRouterWithChatbot(t, tracker, nil, nil, nil, nil, chatbot, nil)

	// 1. Bloqueado en initializing y curation_finished -> 503 not_ready con Retry-After y state.
	tracker.Apply("m1", state.CurationFinished)
	rec503 := httptest.NewRecorder()
	router.ServeHTTP(rec503, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"Hola"}`)))
	if rec503.Code != http.StatusServiceUnavailable || rec503.Header().Get("Retry-After") == "" ||
		!strings.Contains(rec503.Body.String(), `"not_ready"`) || !strings.Contains(rec503.Body.String(), `"curation_finished"`) {
		t.Fatalf("expected 503 not_ready with curation_finished state, got %d body=%s", rec503.Code, rec503.Body.String())
	}

	// Avanzar a indexed.
	tracker.Apply("m2", state.Indexed)

	// 2. GET /api/status expone state + features.{vote,recommendations,chat}.
	recStatus := httptest.NewRecorder()
	router.ServeHTTP(recStatus, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	var statusPayload map[string]any
	_ = json.Unmarshal(recStatus.Body.Bytes(), &statusPayload)
	features, _ := statusPayload["features"].(map[string]any)
	if len(statusPayload) != 2 || len(features) != 3 || features["vote"] != true || features["recommendations"] != true || features["chat"] != true {
		t.Fatalf("GET /api/status schema drifted: %v", statusPayload)
	}

	// 3. GET /api/chat -> 405 Method Not Allowed.
	rec405 := httptest.NewRecorder()
	router.ServeHTTP(rec405, httptest.NewRequest(http.MethodGet, "/api/chat", nil))
	if rec405.Code != http.StatusMethodNotAllowed || rec405.Header().Get("Allow") != "POST" {
		t.Fatalf("expected 405 Allow=POST, got %d allow=%q", rec405.Code, rec405.Header().Get("Allow"))
	}

	// 4. Validaciones estrictas 400 invalid_request.
	for _, tc := range []struct {
		name  string
		body  string
		field string
	}{
		{"empty body", "", "body"},
		{"unknown field", `{"message":"Hola","extra":1}`, "body"},
		{"empty message", `{"message":"  "}`, "message"},
		{"too long message", `{"message":"` + strings.Repeat("x", 1001) + `"}`, "message"},
		{"bad role", `{"message":"Hola","history":[{"role":"system","content":"x"}]}`, "history"},
		{"unknown user_id", `{"message":"Hola","user_id":"usr_0000"}`, "user_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(tc.body)))
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"field":"`+tc.field+`"`) {
				t.Fatalf("expected 400 field=%s, got %d body=%s", tc.field, rec.Code, rec.Body.String())
			}
		})
	}

	// 5. Cookie lang=es + user_id válido -> 200 OK con Vary: Cookie y Content-Language: es.
	reqES := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"Sci-fi de los 90","user_id":"usr_0001"}`))
	reqES.AddCookie(&http.Cookie{Name: "lang", Value: "es"})
	recES := httptest.NewRecorder()
	router.ServeHTTP(recES, reqES)
	if recES.Code != http.StatusOK || recES.Header().Get("Content-Language") != "es" || recES.Header().Get("Vary") != "Cookie" {
		t.Fatalf("expected 200 Content-Language=es Vary=Cookie, got %d lang=%q vary=%q body=%s",
			recES.Code, recES.Header().Get("Content-Language"), recES.Header().Get("Vary"), recES.Body.String())
	}
	if seenReq.Lang != "es" || seenReq.UserID != "usr_0001" {
		t.Fatalf("unexpected forwarded request: %+v", seenReq)
	}

	// 6. Sin cookie -> default "en" y Content-Language: en.
	recEN := httptest.NewRecorder()
	router.ServeHTTP(recEN, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"Recommend a sci-fi movie"}`)))
	if recEN.Code != http.StatusOK || recEN.Header().Get("Content-Language") != "en" || seenReq.Lang != "en" {
		t.Fatalf("expected default en, got %d lang=%q forwarded=%q", recEN.Code, recEN.Header().Get("Content-Language"), seenReq.Lang)
	}

	// 7. Fallo de chatbot en estado indexed -> 503 dependency_unavailable (nunca not_ready).
	failChatbot = true
	recDep := httptest.NewRecorder()
	router.ServeHTTP(recDep, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"Hola"}`)))
	if recDep.Code != http.StatusServiceUnavailable || recDep.Header().Get("Retry-After") == "" || !strings.Contains(recDep.Body.String(), `"dependency_unavailable"`) {
		t.Fatalf("expected 503 dependency_unavailable, got %d retry=%q body=%s", recDep.Code, recDep.Header().Get("Retry-After"), recDep.Body.String())
	}
}

func TestPartialTranslationOfMovieDetailAndUserReviews(t *testing.T) {
	const movieID = "573a13a4f29313caabd10527"
	tracker := state.NewTracker()
	tracker.Apply("m1", state.CurationFinished)

	// Translates every text except the ones containing "untranslatable".
	translator := &fakeTranslatorClient{
		translateFn: func(_ context.Context, targetLang string, items []clients.TranslateItem) ([]clients.TranslateResult, error) {
			out := make([]clients.TranslateResult, len(items))
			for i, it := range items {
				if strings.Contains(it.Text, "untranslatable") {
					code := "unavailable"
					out[i] = clients.TranslateResult{ID: it.ID, Error: &code}
					continue
				}
				txt := "[" + targetLang + "] " + it.Text
				out[i] = clients.TranslateResult{ID: it.ID, Text: &txt}
			}
			return out, nil
		},
	}

	var movieJSON string
	catalog := &fakeCatalogClient{
		getMovieFn: func(context.Context, string) (json.RawMessage, error) {
			return json.RawMessage(movieJSON), nil
		},
		listUserReviewsFn: func(context.Context, string, url.Values) (json.RawMessage, error) {
			return json.RawMessage(`{
				"items":[
					{"id":"r1","movie_id":"` + movieID + `","user_id":"usr_0001","comment":"Loved it"},
					{"id":"r2","movie_id":"` + movieID + `","user_id":"usr_0001","comment":"An untranslatable pun"}
				],
				"page":1,"page_size":10,"total":2
			}`), nil
		},
		getMoviesByIDsFn: func(_ context.Context, ids []string) ([]clients.MovieSummary, error) {
			return []clients.MovieSummary{{ID: movieID, Title: "The Matrix"}}, nil
		},
	}
	router := newTestRouterWithTranslator(t, tracker, catalog, nil, nil, translator, nil)

	// Movie detail: plot translated, fullplot failed -> "es, en".
	movieJSON = `{"id":"` + movieID + `","title":"The Matrix","plot":"A hacker learns the truth.","fullplot":"An untranslatable long synopsis."}`
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID, "es"))
	var movieOut map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &movieOut)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es, en" ||
		movieOut["plot"] != "[es] A hacker learns the truth." || movieOut["fullplot"] != "An untranslatable long synopsis." || movieOut["title"] != "The Matrix" {
		t.Fatalf("movie detail partial: code=%d lang=%q body=%s", rec.Code, rec.Header().Get("Content-Language"), rec.Body.String())
	}

	// Movie detail with both texts translated stays "es".
	movieJSON = `{"id":"` + movieID + `","title":"The Matrix","plot":"A hacker learns the truth.","fullplot":"Thomas Anderson discovers the Matrix."}`
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/movies/"+movieID, "es"))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es" {
		t.Fatalf("movie detail full translation expected es: code=%d lang=%q", rec.Code, rec.Header().Get("Content-Language"))
	}

	// User reviews: one translated, one kept, movie still hydrated.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, newRequestWithLangCookies(http.MethodGet, "/api/users/usr_0001/reviews", "es"))
	var userPage struct {
		Items []struct {
			Comment string `json:"comment"`
			Movie   *struct {
				Title string `json:"title"`
			} `json:"movie"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &userPage); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "es, en" || rec.Header().Get("Vary") != "Cookie" ||
		len(userPage.Items) != 2 || userPage.Items[0].Comment != "[es] Loved it" || userPage.Items[1].Comment != "An untranslatable pun" ||
		userPage.Items[0].Movie == nil || userPage.Items[0].Movie.Title != "The Matrix" || userPage.Items[1].Movie == nil {
		t.Fatalf("user reviews partial: code=%d lang=%q body=%s", rec.Code, rec.Header().Get("Content-Language"), rec.Body.String())
	}
}
