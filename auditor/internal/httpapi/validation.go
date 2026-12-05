package httpapi

import (
	"net/url"
	"strconv"
	"strings"

	"dcic-flix26/auditor/internal/domain"
)

const (
	defaultPage     = 1
	defaultPageSize = 24
	maxPageSize     = 100
)

type validationError struct {
	field   string
	message string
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

func parseRecordFilter(queryParams url.Values) (domain.RecordFilter, *validationError) {
	page, pageSize, err := parsePagination(queryParams)
	if err != nil {
		return domain.RecordFilter{}, err
	}

	category, err := singleOptionalFilter(queryParams, "category")
	if err != nil {
		return domain.RecordFilter{}, err
	}
	if category != "" && !domain.IsValidCategory(category) {
		return domain.RecordFilter{}, &validationError{field: "category", message: "invalid category filter"}
	}

	collection, err := singleOptionalFilter(queryParams, "collection")
	if err != nil {
		return domain.RecordFilter{}, err
	}
	if collection != "" && !domain.IsValidCollection(collection) {
		return domain.RecordFilter{}, &validationError{field: "collection", message: "invalid collection filter"}
	}

	action, err := singleOptionalFilter(queryParams, "action")
	if err != nil {
		return domain.RecordFilter{}, err
	}
	if action != "" && !domain.IsValidAction(action) {
		return domain.RecordFilter{}, &validationError{field: "action", message: "invalid action filter"}
	}

	source, err := singleOptionalFilter(queryParams, "source")
	if err != nil {
		return domain.RecordFilter{}, err
	}
	if source != "" && !domain.IsValidSource(source) {
		return domain.RecordFilter{}, &validationError{field: "source", message: "invalid source filter"}
	}

	documentID, err := singleOptionalFilter(queryParams, "document_id")
	if err != nil {
		return domain.RecordFilter{}, err
	}
	if documentID != "" && !domain.IsValidHexID(documentID) {
		return domain.RecordFilter{}, &validationError{field: "document_id", message: "document_id must be a 24-character lowercase hex string"}
	}

	return domain.RecordFilter{
		Category:   category,
		Collection: collection,
		Action:     action,
		Source:     source,
		DocumentID: documentID,
		Page:       page,
		PageSize:   pageSize,
	}, nil
}

func singleOptionalFilter(queryParams url.Values, key string) (string, *validationError) {
	if !queryParams.Has(key) {
		return "", nil
	}
	values := queryParams[key]
	if len(values) > 1 {
		return "", &validationError{field: key, message: key + " must be a single value"}
	}
	if strings.TrimSpace(values[0]) == "" {
		return "", nil
	}
	return values[0], nil
}
