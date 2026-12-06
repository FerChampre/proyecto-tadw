package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RecommendationItem represents one recommended movie entry from recommender.
type RecommendationItem struct {
	MovieID string  `json:"movie_id"`
	Score   float64 `json:"score"`
}

// UserRecommendations mirrors recommender GET /v1/users/{user_id}/recommendations.
type UserRecommendations struct {
	Strategy string               `json:"strategy"`
	Items    []RecommendationItem `json:"items"`
}

// SimilarMovies mirrors recommender GET /v1/movies/{movie_id}/similar.
type SimilarMovies struct {
	Items []RecommendationItem `json:"items"`
}

// RecommenderClient abstracts HTTP calls to recommender.
type RecommenderClient interface {
	GetUserRecommendations(ctx context.Context, userID string, limit int) (UserRecommendations, error)
	GetSimilarMovies(ctx context.Context, movieID string, limit int) (SimilarMovies, error)
}

// HTTPRecommenderClient calls recommender over HTTP with a bounded per-request timeout.
type HTTPRecommenderClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPRecommenderClient creates a recommender HTTP client.
func NewHTTPRecommenderClient(baseURL string, timeout time.Duration) *HTTPRecommenderClient {
	return &HTTPRecommenderClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (client *HTTPRecommenderClient) GetUserRecommendations(ctx context.Context, userID string, limit int) (UserRecommendations, error) {
	query := url.Values{}
	query.Set("limit", strconv.Itoa(limit))
	endpoint := fmt.Sprintf("%s/v1/users/%s/recommendations?%s", client.baseURL, url.PathEscape(userID), query.Encode())

	raw, err := client.get(ctx, endpoint)
	if err != nil {
		return UserRecommendations{}, err
	}

	var parsed UserRecommendations
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return UserRecommendations{}, fmt.Errorf("%w: decode user recommendations: %v", ErrDependencyUnavailable, err)
	}
	if parsed.Strategy == "" || parsed.Items == nil {
		return UserRecommendations{}, fmt.Errorf("%w: incomplete user recommendations payload", ErrDependencyUnavailable)
	}
	return parsed, nil
}

func (client *HTTPRecommenderClient) GetSimilarMovies(ctx context.Context, movieID string, limit int) (SimilarMovies, error) {
	query := url.Values{}
	query.Set("limit", strconv.Itoa(limit))
	endpoint := fmt.Sprintf("%s/v1/movies/%s/similar?%s", client.baseURL, url.PathEscape(movieID), query.Encode())

	raw, err := client.get(ctx, endpoint)
	if err != nil {
		return SimilarMovies{}, err
	}

	var parsed SimilarMovies
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return SimilarMovies{}, fmt.Errorf("%w: decode similar movies: %v", ErrDependencyUnavailable, err)
	}
	if parsed.Items == nil {
		return SimilarMovies{}, fmt.Errorf("%w: incomplete similar movies payload", ErrDependencyUnavailable)
	}
	return parsed, nil
}

func (client *HTTPRecommenderClient) get(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrDependencyUnavailable, err)
	}
	resp, err := client.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request recommender: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %v", ErrDependencyUnavailable, err)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		return body, nil
	case http.StatusNotFound:
		return nil, ErrNotFound
	default:
		// Includes 503 not_ready during warm-start model load: always maps to dependency_unavailable.
		return nil, fmt.Errorf("%w: recommender returned status %d", ErrDependencyUnavailable, resp.StatusCode)
	}
}
