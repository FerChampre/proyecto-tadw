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

// ScoredMovie representa un ítem rankeado devuelto por recommender.
type ScoredMovie struct {
	MovieID string  `json:"movie_id"`
	Score   float64 `json:"score"`
}

// SearchParams agrupa filtros para GET /v1/search en recommender.
type SearchParams struct {
	Query    string
	Genre    string
	YearFrom *int
	YearTo   *int
	Limit    int
}

// RecommenderClient abstrae las consultas al servicio recommender.
type RecommenderClient interface {
	Search(ctx context.Context, params SearchParams) ([]ScoredMovie, error)
	GetUserRecommendations(ctx context.Context, userID string, limit int) ([]ScoredMovie, error)
	GetSimilarMovies(ctx context.Context, movieID string, limit int) ([]ScoredMovie, error)
}

// HTTPRecommenderClient implementa RecommenderClient sobre HTTP.
type HTTPRecommenderClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPRecommenderClient crea un cliente HTTP para recommender.
func NewHTTPRecommenderClient(baseURL string, timeout time.Duration) *HTTPRecommenderClient {
	return &HTTPRecommenderClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (c *HTTPRecommenderClient) Search(ctx context.Context, params SearchParams) ([]ScoredMovie, error) {
	q := url.Values{}
	if strings.TrimSpace(params.Query) != "" {
		q.Set("q", strings.TrimSpace(params.Query))
	}
	if strings.TrimSpace(params.Genre) != "" {
		q.Set("genre", strings.TrimSpace(params.Genre))
	}
	if params.YearFrom != nil {
		q.Set("year_from", strconv.Itoa(*params.YearFrom))
	}
	if params.YearTo != nil {
		q.Set("year_to", strconv.Itoa(*params.YearTo))
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 8
	}
	q.Set("limit", strconv.Itoa(limit))
	return c.getItems(ctx, c.baseURL+"/v1/search?"+q.Encode(), false)
}

func (c *HTTPRecommenderClient) GetUserRecommendations(ctx context.Context, userID string, limit int) ([]ScoredMovie, error) {
	if limit <= 0 {
		limit = 8
	}
	endpoint := fmt.Sprintf("%s/v1/users/%s/recommendations?limit=%d", c.baseURL, url.PathEscape(userID), limit)
	return c.getItems(ctx, endpoint, false)
}

func (c *HTTPRecommenderClient) GetSimilarMovies(ctx context.Context, movieID string, limit int) ([]ScoredMovie, error) {
	if limit <= 0 {
		limit = 8
	}
	endpoint := fmt.Sprintf("%s/v1/movies/%s/similar?limit=%d", c.baseURL, url.PathEscape(movieID), limit)
	return c.getItems(ctx, endpoint, true)
}

func (c *HTTPRecommenderClient) getItems(ctx context.Context, endpoint string, emptyOn404 bool) ([]ScoredMovie, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build recommender request: %v", ErrDependencyUnavailable, err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request recommender: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read recommender response: %v", ErrDependencyUnavailable, err)
	}
	if emptyOn404 && resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: unexpected recommender status %d", ErrDependencyUnavailable, resp.StatusCode)
	}
	var payload struct {
		Items []ScoredMovie `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%w: decode recommender response: %v", ErrDependencyUnavailable, err)
	}
	return payload.Items, nil
}
