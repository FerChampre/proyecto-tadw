package clients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MovieSummaryIMDB representa la subestructura imdb de MovieSummary.
type MovieSummaryIMDB struct {
	Rating *float64 `json:"rating"`
}

// MovieSummary coincide con el contrato público de catalog-api.
type MovieSummary struct {
	ID     string           `json:"id"`
	Title  string           `json:"title"`
	Year   *int             `json:"year"`
	Genres []string         `json:"genres"`
	Poster *string          `json:"poster"`
	IMDB   MovieSummaryIMDB `json:"imdb"`
}

// MovieDetailIMDB contiene metadatos de IMDb en la vista detallada.
type MovieDetailIMDB struct {
	ID     *int     `json:"id"`
	Rating *float64 `json:"rating"`
	Votes  *int     `json:"votes"`
}

// MovieDetail coincide con la ficha completa devuelta por catalog-api /v1/movies/{id}.
type MovieDetail struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	Year      *int            `json:"year"`
	Runtime   *int            `json:"runtime"`
	Genres    []string        `json:"genres"`
	Plot      string          `json:"plot"`
	Fullplot  *string         `json:"fullplot"`
	Poster    *string         `json:"poster"`
	Cast      []string        `json:"cast"`
	Directors []string        `json:"directors"`
	Writers   []string        `json:"writers"`
	Countries []string        `json:"countries"`
	Languages []string        `json:"languages"`
	Released  *string         `json:"released"`
	Rated     *string         `json:"rated"`
	Type      string          `json:"type"`
	IMDB      MovieDetailIMDB `json:"imdb"`
}

// ToSummary proyecta una ficha completa al formato MovieSummary para las tarjetas de respuesta.
func (m MovieDetail) ToSummary() MovieSummary {
	genres := m.Genres
	if genres == nil {
		genres = []string{}
	}
	return MovieSummary{
		ID:     m.ID,
		Title:  m.Title,
		Year:   m.Year,
		Genres: genres,
		Poster: m.Poster,
		IMDB: MovieSummaryIMDB{
			Rating: m.IMDB.Rating,
		},
	}
}

// CatalogClient abstrae las consultas al microservicio catalog-api.
type CatalogClient interface {
	ListMovies(ctx context.Context, query, genre string, pageSize int) ([]MovieSummary, error)
	GetMovie(ctx context.Context, movieID string) (*MovieDetail, error)
	GetMoviesByIDs(ctx context.Context, ids []string) (map[string]MovieDetail, error)
}

// HTTPCatalogClient implementa CatalogClient sobre HTTP con timeouts acotados.
type HTTPCatalogClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPCatalogClient crea un cliente HTTP para catalog-api.
func NewHTTPCatalogClient(baseURL string, timeout time.Duration) *HTTPCatalogClient {
	return &HTTPCatalogClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (c *HTTPCatalogClient) ListMovies(ctx context.Context, query, genre string, pageSize int) ([]MovieSummary, error) {
	if pageSize <= 0 {
		pageSize = 5
	}
	params := url.Values{}
	params.Set("page", "1")
	params.Set("page_size", strconv.Itoa(pageSize))
	if q := strings.TrimSpace(query); q != "" {
		params.Set("q", q)
	}
	if g := strings.TrimSpace(genre); g != "" {
		params.Set("genre", g)
	}
	endpoint := c.baseURL + "/v1/movies?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build catalog list request: %v", ErrDependencyUnavailable, err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request catalog-api: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read catalog list response: %v", ErrDependencyUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: unexpected catalog status %d", ErrDependencyUnavailable, resp.StatusCode)
	}
	var payload struct {
		Items []MovieSummary `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%w: decode catalog list response: %v", ErrDependencyUnavailable, err)
	}
	return payload.Items, nil
}

func (c *HTTPCatalogClient) GetMovie(ctx context.Context, movieID string) (*MovieDetail, error) {
	endpoint := c.baseURL + "/v1/movies/" + url.PathEscape(movieID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build catalog get request: %v", ErrDependencyUnavailable, err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request catalog-api: %v", ErrDependencyUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read catalog detail response: %v", ErrDependencyUnavailable, err)
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: unexpected catalog detail status %d", ErrDependencyUnavailable, resp.StatusCode)
	}
	var detail MovieDetail
	if err := json.Unmarshal(body, &detail); err != nil {
		return nil, fmt.Errorf("%w: decode catalog detail: %v", ErrDependencyUnavailable, err)
	}
	return &detail, nil
}

func (c *HTTPCatalogClient) GetMoviesByIDs(ctx context.Context, ids []string) (map[string]MovieDetail, error) {
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	out := make(map[string]MovieDetail, len(unique))
	if len(unique) == 0 {
		return out, nil
	}

	const maxWorkers = 6
	sem := make(chan struct{}, maxWorkers)
	var (
		mu          sync.Mutex
		wg          sync.WaitGroup
		depFailures int
	)
	for _, id := range unique {
		wg.Add(1)
		go func(movieID string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			detail, err := c.GetMovie(ctx, movieID)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if !errors.Is(err, ErrNotFound) {
					depFailures++
				}
				return
			}
			out[movieID] = *detail
		}(id)
	}
	wg.Wait()

	if ctx.Err() != nil {
		return nil, fmt.Errorf("%w: %v", ErrDependencyUnavailable, ctx.Err())
	}
	if len(out) == 0 && depFailures == len(unique) {
		return nil, fmt.Errorf("%w: all catalog detail lookups failed", ErrDependencyUnavailable)
	}
	return out, nil
}
