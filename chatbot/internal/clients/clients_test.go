package clients

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCatalogClientListGetAndBatchHydrate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/movies":
			if got := r.URL.Query().Get("q"); got != "Inception" {
				t.Fatalf("unexpected q=%q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": "507f1f77bcf86cd799439011", "title": "Inception", "genres": []string{"Sci-Fi"}}},
			})
		case "/v1/movies/507f1f77bcf86cd799439011":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "507f1f77bcf86cd799439011",
				"title":  "Inception",
				"genres": []string{"Sci-Fi"},
				"plot":   "A thief enters dreams.",
			})
		case "/v1/movies/000000000000000000000000":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	client := NewHTTPCatalogClient(srv.URL, time.Second)
	list, err := client.ListMovies(context.Background(), "Inception", "", 5)
	if err != nil || len(list) != 1 || list[0].Title != "Inception" {
		t.Fatalf("ListMovies failed: list=%+v err=%v", list, err)
	}

	hydrated, err := client.GetMoviesByIDs(context.Background(), []string{
		"507f1f77bcf86cd799439011",
		"000000000000000000000000",
		"507f1f77bcf86cd799439011",
	})
	if err != nil {
		t.Fatalf("GetMoviesByIDs err=%v", err)
	}
	if len(hydrated) != 1 || hydrated["507f1f77bcf86cd799439011"].Plot != "A thief enters dreams." {
		t.Fatalf("unexpected hydrated map: %+v", hydrated)
	}
}

func TestRecommenderClientEndpointsAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/search":
			if r.URL.Query().Get("genre") != "Sci-Fi" || r.URL.Query().Get("year_from") != "1990" {
				t.Fatalf("unexpected search query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"movie_id": "507f1f77bcf86cd799439011", "score": 0.91}},
			})
		case "/v1/users/usr_0001/recommendations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"strategy": "personalized",
				"items":    []map[string]any{{"movie_id": "507f1f77bcf86cd799439012", "score": 0.88}},
			})
		case "/v1/movies/507f1f77bcf86cd799439099/similar":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	client := NewHTTPRecommenderClient(srv.URL, time.Second)
	yf := 1990
	yt := 1999
	hits, err := client.Search(context.Background(), SearchParams{Query: "space", Genre: "Sci-Fi", YearFrom: &yf, YearTo: &yt, Limit: 5})
	if err != nil || len(hits) != 1 || hits[0].MovieID != "507f1f77bcf86cd799439011" {
		t.Fatalf("Search failed: hits=%+v err=%v", hits, err)
	}

	recs, err := client.GetUserRecommendations(context.Background(), "usr_0001", 5)
	if err != nil || len(recs) != 1 || recs[0].MovieID != "507f1f77bcf86cd799439012" {
		t.Fatalf("GetUserRecommendations failed: recs=%+v err=%v", recs, err)
	}

	sim, err := client.GetSimilarMovies(context.Background(), "507f1f77bcf86cd799439099", 5)
	if err != nil || len(sim) != 0 {
		t.Fatalf("404 similar should return empty nil err, got sim=%+v err=%v", sim, err)
	}
}

func TestLLMAdapterClientChatAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Test-Mode") {
		default:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["json_schema"] == nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"content": "ok", "provider": "local", "model": "qwen2.5:0.5b"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"content": `{"reply":"ok"}`, "provider": "remote", "model": "gemini"})
		}
	}))
	defer srv.Close()

	client := NewHTTPLLMAdapterClient(srv.URL, time.Second)
	res, err := client.Chat(context.Background(), ChatRequest{
		System:     "sys",
		Messages:   []ChatMessage{{Role: "user", Content: "hi"}},
		JSONSchema: json.RawMessage(`{"type":"object"}`),
	})
	if err != nil || res.Provider != "remote" || res.Content != `{"reply":"ok"}` {
		t.Fatalf("Chat failed: res=%+v err=%v", res, err)
	}

	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer downSrv.Close()

	slowClient := NewHTTPLLMAdapterClient(downSrv.URL, 40*time.Millisecond)
	_, err = slowClient.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
	if !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable on timeout, got %v", err)
	}
}
