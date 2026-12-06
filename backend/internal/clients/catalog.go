package clients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// MovieSummaryIMDB represents the nested imdb object in MovieSummary.
type MovieSummaryIMDB struct {
	Rating *float64 `json:"rating"`
}

// MovieSummary mirrors catalog-api's MovieSummary view (01-modelo-canonico.md §4).
type MovieSummary struct {
	ID     string           `json:"id"`
	Title  string           `json:"title"`
	Year   *int             `json:"year"`
	Genres []string         `json:"genres"`
	Poster *string          `json:"poster"`
	IMDB   MovieSummaryIMDB `json:"imdb"`
}

// CatalogClient abstracts HTTP calls to catalog-api.
type CatalogClient interface {
	ListMovies(ctx context.Context, query url.Values) (json.RawMessage, error)
	GetMovie(ctx context.Context, movieID string) (json.RawMessage, error)
	MovieExists(ctx context.Context, movieID string) (bool, error)
	GetMoviesByIDs(ctx context.Context, movieIDs []string) ([]MovieSummary, error)
	ListMovieReviews(ctx context.Context, movieID string, query url.Values) (json.RawMessage, error)
	ListUserReviews(ctx context.Context, userID string, query url.Values) (json.RawMessage, error)
}

// HTTPCatalogClient calls catalog-api over HTTP with a bounded per-request timeout.
type HTTPCatalogClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPCatalogClient creates a catalog-api HTTP client.
func NewHTTPCatalogClient(baseURL string, timeout time.Duration) *HTTPCatalogClient {
	return &HTTPCatalogClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (client *HTTPCatalogClient) ListMovies(ctx context.Context, query url.Values) (json.RawMessage, error) {
	endpoint := client.baseURL + "/v1/movies"
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return client.getRawJSON(ctx, endpoint)
}

func (client *HTTPCatalogClient) GetMovie(ctx context.Context, movieID string) (json.RawMessage, error) {
	endpoint := fmt.Sprintf("%s/v1/movies/%s", client.baseURL, url.PathEscape(movieID))
	return client.getRawJSON(ctx, endpoint)
}

func (client *HTTPCatalogClient) MovieExists(ctx context.Context, movieID string) (bool, error) {
	_, err := client.GetMovie(ctx, movieID)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return false, err
}

func (client *HTTPCatalogClient) GetMoviesByIDs(ctx context.Context, movieIDs []string) ([]MovieSummary, error) {
	if len(movieIDs) == 0 {
		return []MovieSummary{}, nil
	}
	query := url.Values{}
	query.Set("ids", strings.Join(movieIDs, ","))
	raw, err := client.ListMovies(ctx, query)
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Items []MovieSummary `json:"items"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("%w: decode catalog batch movies: %v", ErrDependencyUnavailable, err)
	}
	if envelope.Items == nil {
		return []MovieSummary{}, nil
	}
	return envelope.Items, nil
}

func (client *HTTPCatalogClient) ListMovieReviews(ctx context.Context, movieID string, query url.Values) (json.RawMessage, error) {
	endpoint := fmt.Sprintf("%s/v1/movies/%s/reviews", client.baseURL, url.PathEscape(movieID))
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return client.getRawJSON(ctx, endpoint)
}

func (client *HTTPCatalogClient) ListUserReviews(ctx context.Context, userID string, query url.Values) (json.RawMessage, error) {
	endpoint := fmt.Sprintf("%s/v1/users/%s/reviews", client.baseURL, url.PathEscape(userID))
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return client.getRawJSON(ctx, endpoint)
}

func (client *HTTPCatalogClient) getRawJSON(ctx context.Context, endpoint string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrDependencyUnavailable, err)
	}
	resp, err := client.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request catalog-api: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()
	return mapRawJSONResponse(resp)
}
