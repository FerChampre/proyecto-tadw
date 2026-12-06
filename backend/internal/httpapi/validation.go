package httpapi

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"dcic-flix26/backend/internal/genres"
)

const (
	defaultPage     = 1
	defaultPageSize = 24
	maxPageSize     = 100
	defaultLimit    = 10
	maxLimit        = 50
)

var hexIDRegex = regexp.MustCompile(`^[0-9a-f]{24}$`)

type validationError struct {
	field   string
	message string
}

type strictInt struct {
	val int
}

func (target *strictInt) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || strings.ContainsAny(trimmed, ".eE\"truefalsenull") {
		return fmt.Errorf("expected integer, got %s", trimmed)
	}
	parsedInt, err := strconv.Atoi(trimmed)
	if err != nil {
		return err
	}
	target.val = parsedInt
	return nil
}

func isValidHexID(raw string) bool {
	return hexIDRegex.MatchString(raw)
}

func parsePagination(queryParams url.Values) (int, int, *validationError) {
	page := defaultPage
	if queryParams.Has("page") {
		if len(queryParams["page"]) > 1 {
			return 0, 0, &validationError{field: "page", message: "page must be a single integer >= 1"}
		}
		raw := strings.TrimSpace(queryParams.Get("page"))
		parsedPage, err := strconv.Atoi(raw)
		if err != nil || parsedPage < 1 {
			return 0, 0, &validationError{field: "page", message: "page must be an integer >= 1"}
		}
		page = parsedPage
	}

	pageSize := defaultPageSize
	if queryParams.Has("page_size") {
		if len(queryParams["page_size"]) > 1 {
			return 0, 0, &validationError{field: "page_size", message: "page_size must be a single integer between 1 and 100"}
		}
		raw := strings.TrimSpace(queryParams.Get("page_size"))
		parsedPageSize, err := strconv.Atoi(raw)
		if err != nil || parsedPageSize < 1 || parsedPageSize > maxPageSize {
			return 0, 0, &validationError{field: "page_size", message: "page_size must be an integer between 1 and 100"}
		}
		pageSize = parsedPageSize
	}

	return page, pageSize, nil
}

func parseLimit(queryParams url.Values) (int, *validationError) {
	if !queryParams.Has("limit") {
		return defaultLimit, nil
	}
	if len(queryParams["limit"]) > 1 {
		return 0, &validationError{field: "limit", message: "limit must be a single integer between 1 and 50"}
	}
	raw := strings.TrimSpace(queryParams.Get("limit"))
	parsedLimit, err := strconv.Atoi(raw)
	if err != nil || parsedLimit < 1 || parsedLimit > maxLimit {
		return 0, &validationError{field: "limit", message: "limit must be an integer between 1 and 50"}
	}
	return parsedLimit, nil
}

func parseMovieListQuery(queryParams url.Values) (url.Values, *validationError) {
	page, pageSize, err := parsePagination(queryParams)
	if err != nil {
		return nil, err
	}

	var searchQuery string
	if queryParams.Has("q") {
		if len(queryParams["q"]) > 1 {
			return nil, &validationError{field: "q", message: "q must be a single string"}
		}
		searchQuery = strings.TrimSpace(queryParams.Get("q"))
	}

	var genre string
	if queryParams.Has("genre") {
		if len(queryParams["genre"]) > 1 {
			return nil, &validationError{field: "genre", message: "genre must be a single value"}
		}
		genre = strings.TrimSpace(queryParams.Get("genre"))
		if genre != "" && !genres.IsValid(genre) {
			return nil, &validationError{field: "genre", message: "genre is not in closed catalog"}
		}
	}

	// Explicitly reconstruct query parameters without forwarding "ids".
	forwarded := url.Values{}
	forwarded.Set("page", strconv.Itoa(page))
	forwarded.Set("page_size", strconv.Itoa(pageSize))
	if searchQuery != "" {
		forwarded.Set("q", searchQuery)
	}
	if genre != "" {
		forwarded.Set("genre", genre)
	}
	return forwarded, nil
}
