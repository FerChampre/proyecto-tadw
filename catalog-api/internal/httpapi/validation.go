package httpapi

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"dcic-flix26/catalog-api/internal/normalizer"
)

const (
	defaultPage     = 1
	defaultPageSize = 24
	maxPageSize     = 100
	maxBatchIDs     = 100
)

type validationError struct {
	field   string
	message string
}

func parsePagination(queryParams url.Values) (int, int, *validationError) {
	page := defaultPage
	if queryParams.Has("page") {
		raw := strings.TrimSpace(queryParams.Get("page"))
		parsedPage, err := strconv.Atoi(raw)
		if err != nil || parsedPage < 1 {
			return 0, 0, &validationError{field: "page", message: "page must be an integer >= 1"}
		}
		page = parsedPage
	}

	pageSize := defaultPageSize
	if queryParams.Has("page_size") {
		raw := strings.TrimSpace(queryParams.Get("page_size"))
		parsedPageSize, err := strconv.Atoi(raw)
		if err != nil || parsedPageSize < 1 || parsedPageSize > maxPageSize {
			return 0, 0, &validationError{field: "page_size", message: "page_size must be an integer between 1 and 100"}
		}
		pageSize = parsedPageSize
	}

	return page, pageSize, nil
}

func parseBatchIDs(raw string) ([]bson.ObjectID, *validationError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, &validationError{field: "ids", message: "ids must not be empty"}
	}

	parts := strings.Split(trimmed, ",")
	if len(parts) > maxBatchIDs {
		return nil, &validationError{field: "ids", message: fmt.Sprintf("ids supports at most %d identifiers", maxBatchIDs)}
	}

	seen := make(map[string]struct{}, len(parts))
	objectIDs := make([]bson.ObjectID, 0, len(parts))
	for _, rawPart := range parts {
		trimmedID := strings.TrimSpace(rawPart)
		if !normalizer.IsValidHexID(trimmedID) {
			return nil, &validationError{field: "ids", message: fmt.Sprintf("invalid movie id %q", trimmedID)}
		}
		if _, isDuplicate := seen[trimmedID]; isDuplicate {
			continue
		}
		seen[trimmedID] = struct{}{}
		objectID, err := bson.ObjectIDFromHex(trimmedID)
		if err != nil {
			return nil, &validationError{field: "ids", message: fmt.Sprintf("invalid movie id %q", trimmedID)}
		}
		objectIDs = append(objectIDs, objectID)
	}
	return objectIDs, nil
}
