package clients

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestCatalogClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/movies":
			if r.URL.Query().Get("ids") == "id1,id2" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"items":[{"id":"id1","title":"Movie 1","year":2000,"genres":["Drama"],"poster":null,"imdb":{"rating":7.5}}]}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"items":[],"page":1,"page_size":24,"total":0}`))
		case "/v1/movies/573a13a4f29313caabd10527":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"573a13a4f29313caabd10527"}`))
		case "/v1/movies/573a13a4f29313caabd99999":
			w.WriteHeader(http.StatusNotFound)
		case "/v1/movies/573a13a4f29313caabd10527/reviews":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"items":[],"page":1,"page_size":24,"total":0}`))
		case "/v1/users/usr_0001/reviews":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"items":[],"page":1,"page_size":24,"total":0}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	client := NewHTTPCatalogClient(server.URL, time.Second)
	ctx := context.Background()

	if _, err := client.ListMovies(ctx, url.Values{"q": {"matrix"}}); err != nil {
		t.Fatalf("ListMovies error: %v", err)
	}
	exists, err := client.MovieExists(ctx, "573a13a4f29313caabd10527")
	if err != nil || !exists {
		t.Fatalf("expected movie to exist, got (%v, %v)", exists, err)
	}
	exists, err = client.MovieExists(ctx, "573a13a4f29313caabd99999")
	if err != nil || exists {
		t.Fatalf("expected movie not to exist without error, got (%v, %v)", exists, err)
	}
	summaries, err := client.GetMoviesByIDs(ctx, []string{"id1", "id2"})
	if err != nil || len(summaries) != 1 || summaries[0].ID != "id1" {
		t.Fatalf("unexpected summaries: %+v, err=%v", summaries, err)
	}
	if _, err := client.ListMovieReviews(ctx, "573a13a4f29313caabd10527", url.Values{}); err != nil {
		t.Fatalf("ListMovieReviews error: %v", err)
	}
	if _, err := client.ListUserReviews(ctx, "usr_0001", url.Values{}); err != nil {
		t.Fatalf("ListUserReviews error: %v", err)
	}
}

func TestRecommenderClientMaps503And404AndTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/users/usr_0001/recommendations":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"strategy":"personalized","items":[{"movie_id":"m1","score":0.9}]}`))
		case "/v1/users/usr_0002/recommendations":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"not_ready","message":"loading","details":{"state":"indexed"}}}`))
		case "/v1/movies/573a13a4f29313caabd99999/similar":
			w.WriteHeader(http.StatusNotFound)
		case "/v1/movies/573a13a4f29313caabd11111/similar":
			time.Sleep(150 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{invalid-json`))
		}
	}))
	defer server.Close()

	client := NewHTTPRecommenderClient(server.URL, 50*time.Millisecond)
	ctx := context.Background()

	recs, err := client.GetUserRecommendations(ctx, "usr_0001", 10)
	if err != nil || recs.Strategy != "personalized" || len(recs.Items) != 1 {
		t.Fatalf("unexpected recs: %+v, err=%v", recs, err)
	}

	if _, err := client.GetUserRecommendations(ctx, "usr_0002", 10); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable for 503 not_ready, got %v", err)
	}

	if _, err := client.GetSimilarMovies(ctx, "573a13a4f29313caabd99999", 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if _, err := client.GetSimilarMovies(ctx, "573a13a4f29313caabd11111", 10); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable on timeout, got %v", err)
	}

	if _, err := client.GetSimilarMovies(ctx, "573a13a4f29313caabd22222", 10); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable on invalid json, got %v", err)
	}
}

func TestAuditorClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/summary":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"total_records":10,"by_category":[],"last_record_at":null}`))
		case "/v1/records":
			if r.URL.Query().Get("page") == "0" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"code":"invalid_request","message":"bad page","details":{"field":"page"}}}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"items":[],"page":1,"page_size":24,"total":0}`))
		}
	}))
	defer server.Close()

	client := NewHTTPAuditorClient(server.URL, time.Second)
	ctx := context.Background()

	if _, err := client.GetSummary(ctx); err != nil {
		t.Fatalf("GetSummary error: %v", err)
	}
	if _, err := client.GetRecords(ctx, url.Values{"page": {"1"}}); err != nil {
		t.Fatalf("GetRecords error: %v", err)
	}
	_, err := client.GetRecords(ctx, url.Values{"page": {"0"}})
	var badReq *BadRequestError
	if !errors.As(err, &badReq) {
		t.Fatalf("expected BadRequestError, got %v", err)
	}
}

func TestTranslatorClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Test-Mode") {
		default:
			if r.URL.Path != "/v1/translate" || r.Method != http.MethodPost {
				w.WriteHeader(http.StatusNotFound)
				return
			}
		}
		if r.URL.Query().Get("slow") == "1" {
			time.Sleep(100 * time.Millisecond)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"target_lang":"es","items":[{"id":"plot","text":"Trama","cached":true,"error":null}]}`))
	}))
	defer server.Close()

	client := NewHTTPTranslatorClient(server.URL, time.Second)
	res, err := client.Translate(context.Background(), "es", []TranslateItem{{ID: "plot", Text: "Plot", PreserveTerms: []string{"Matrix"}}})
	if err != nil || len(res) != 1 || res[0].Text == nil || *res[0].Text != "Trama" || !res[0].Cached {
		t.Fatalf("unexpected result: %+v, err=%v", res, err)
	}

	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer errServer.Close()
	if _, err := NewHTTPTranslatorClient(errServer.URL, time.Second).Translate(context.Background(), "es", []TranslateItem{{ID: "1", Text: "Hi"}}); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable for 503, got %v", err)
	}

	slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowServer.Close()
	if _, err := NewHTTPTranslatorClient(slowServer.URL, 20*time.Millisecond).Translate(context.Background(), "es", []TranslateItem{{ID: "1", Text: "Hi"}}); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable on timeout, got %v", err)
	}
}

func TestChatbotClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"reply":"Te recomiendo Inception.","movies":[{"id":"507f1f77bcf86cd799439011","title":"Inception","year":2010,"genres":["Sci-Fi"],"poster":null,"imdb":{"rating":8.8}}]}`))
	}))
	defer server.Close()

	client := NewHTTPChatbotClient(server.URL, time.Second)
	res, err := client.Chat(context.Background(), ChatbotRequest{Message: "Hola", Lang: "es"})
	if err != nil || res.Reply != "Te recomiendo Inception." || len(res.Movies) != 1 {
		t.Fatalf("unexpected result: %+v, err=%v", res, err)
	}

	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer errServer.Close()
	if _, err := NewHTTPChatbotClient(errServer.URL, time.Second).Chat(context.Background(), ChatbotRequest{Message: "Hola", Lang: "es"}); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable for 503, got %v", err)
	}

	slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowServer.Close()
	if _, err := NewHTTPChatbotClient(slowServer.URL, 20*time.Millisecond).Chat(context.Background(), ChatbotRequest{Message: "Hola", Lang: "es"}); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable on timeout, got %v", err)
	}
}
