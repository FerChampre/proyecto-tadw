package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// UTCMillisLayout formats timestamps as ISO-8601 UTC with millisecond precision.
const UTCMillisLayout = "2006-01-02T15:04:05.000Z"

var (
	canonicalUUIDRegex = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	hexObjectIDRegex   = regexp.MustCompile(`^[0-9a-f]{24}$`)
)

var validCategories = map[string]struct{}{
	"duplicate_movie":     {},
	"missing_title":       {},
	"invalid_year":        {},
	"invalid_runtime":     {},
	"malformed_genres":    {},
	"invalid_imdb_rating": {},
	"invalid_imdb_votes":  {},
	"title_whitespace":    {},
	"spam_comment":        {},
	"invalid_date":        {},
	"orphan_review":       {},
	"duplicate_vote":      {},
	"anonymous_review":    {},
	"rating_wrong_type":   {},
	"rating_out_of_range": {},
	"missing_rating":      {},
}

var validActions = map[string]struct{}{
	"normalized": {},
	"deleted":    {},
	"merged":     {},
	"reassigned": {},
	"imputed":    {},
}

var validCollections = map[string]struct{}{
	"movies":  {},
	"reviews": {},
}

var validSources = map[string]struct{}{
	"rule": {},
	"llm":  {},
}

// AuditRecord represents a persisted and exposed audit record in audit_records.
// LLMInput is the text the LLM evaluated (the review comment); only when source is llm.
type AuditRecord struct {
	RecordID      string    `bson:"_id"`
	Category      string    `bson:"category"`
	Action        string    `bson:"action"`
	Collection    string    `bson:"collection"`
	DocumentID    string    `bson:"document_id"`
	Field         *string   `bson:"field"`
	Before        any       `bson:"before"`
	After         any       `bson:"after"`
	Source        string    `bson:"source"`
	Justification *string   `bson:"justification"`
	LLMInput      *string   `bson:"llm_input"`
	OccurredAt    time.Time `bson:"occurred_at"`
}

type auditRecordJSON struct {
	RecordID      string  `json:"record_id"`
	Category      string  `json:"category"`
	Action        string  `json:"action"`
	Collection    string  `json:"collection"`
	DocumentID    string  `json:"document_id"`
	Field         *string `json:"field"`
	Before        any     `json:"before"`
	After         any     `json:"after"`
	Source        string  `json:"source"`
	Justification *string `json:"justification"`
	LLMInput      *string `json:"llm_input"`
	OccurredAt    string  `json:"occurred_at"`
}

// MarshalJSON serializes AuditRecord matching the canonical AuditRecord contract view.
func (record AuditRecord) MarshalJSON() ([]byte, error) {
	return marshalJSONNoEscape(auditRecordJSON{
		RecordID:      record.RecordID,
		Category:      record.Category,
		Action:        record.Action,
		Collection:    record.Collection,
		DocumentID:    record.DocumentID,
		Field:         record.Field,
		Before:        NormalizeBSONValue(record.Before),
		After:         NormalizeBSONValue(record.After),
		Source:        record.Source,
		Justification: record.Justification,
		LLMInput:      record.LLMInput,
		OccurredAt:    FormatUTCMillis(record.OccurredAt),
	})
}

// SummaryEntry aggregates a single (category, action) pair count.
type SummaryEntry struct {
	Category string `json:"category"`
	Action   string `json:"action"`
	Count    int64  `json:"count"`
}

// Summary represents the macro audit metrics returned by GET /v1/summary.
type Summary struct {
	TotalRecords int64
	ByCategory   []SummaryEntry
	LastRecordAt *time.Time
}

type summaryJSON struct {
	TotalRecords int64          `json:"total_records"`
	ByCategory   []SummaryEntry `json:"by_category"`
	LastRecordAt *string        `json:"last_record_at"`
}

// MarshalJSON guarantees non-null by_category and millisecond-precision last_record_at.
func (summary Summary) MarshalJSON() ([]byte, error) {
	byCategory := summary.ByCategory
	if byCategory == nil {
		byCategory = []SummaryEntry{}
	}
	var lastRecordAt *string
	if summary.LastRecordAt != nil {
		formatted := FormatUTCMillis(*summary.LastRecordAt)
		lastRecordAt = &formatted
	}
	return marshalJSONNoEscape(summaryJSON{
		TotalRecords: summary.TotalRecords,
		ByCategory:   byCategory,
		LastRecordAt: lastRecordAt,
	})
}

// RecordFilter specifies optional AND filters and pagination for GET /v1/records.
type RecordFilter struct {
	Category   string
	Collection string
	Action     string
	Source     string
	DocumentID string
	Page       int
	PageSize   int
}

// Page wraps a paginated list of items following the Page<T> contract.
type Page[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

// MarshalJSON ensures Items never serializes as JSON null.
func (page Page[T]) MarshalJSON() ([]byte, error) {
	items := page.Items
	if items == nil {
		items = []T{}
	}
	type pageAlias struct {
		Items    []T   `json:"items"`
		Page     int   `json:"page"`
		PageSize int   `json:"page_size"`
		Total    int64 `json:"total"`
	}
	return marshalJSONNoEscape(pageAlias{
		Items:    items,
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    page.Total,
	})
}

func marshalJSONNoEscape(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// IsValidCategory reports whether value belongs to the closed 16-category taxonomy.
func IsValidCategory(value string) bool {
	_, ok := validCategories[value]
	return ok
}

// IsValidAction reports whether value is one of the 5 allowed audit actions.
func IsValidAction(value string) bool {
	_, ok := validActions[value]
	return ok
}

// IsValidCollection reports whether value is "movies" or "reviews".
func IsValidCollection(value string) bool {
	_, ok := validCollections[value]
	return ok
}

// IsValidSource reports whether value is "rule" or "llm".
func IsValidSource(value string) bool {
	_, ok := validSources[value]
	return ok
}

// IsValidCanonicalUUID reports whether value matches lowercase 36-char hyphenated UUID format.
func IsValidCanonicalUUID(value string) bool {
	return canonicalUUIDRegex.MatchString(value)
}

// IsValidHexID reports whether value is a 24-character lowercase hex ObjectId string.
func IsValidHexID(value string) bool {
	return hexObjectIDRegex.MatchString(value)
}

// FormatUTCMillis formats t in UTC ISO-8601 with millisecond precision and trailing Z.
func FormatUTCMillis(t time.Time) string {
	return t.UTC().Format(UTCMillisLayout)
}

// ParseRFC3339UTC parses an RFC 3339 timestamp with explicit timezone and normalizes it to UTC.
func ParseRFC3339UTC(raw string) (time.Time, error) {
	if raw == "" || strings.TrimSpace(raw) != raw {
		return time.Time{}, fmt.Errorf("invalid timestamp format")
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid RFC 3339 timestamp: %w", err)
	}
	return parsed.UTC(), nil
}

// NormalizeBSONValue recursively converts MongoDB BSON types (bson.D, bson.A, etc.)
// into JSON-safe native Go values.
func NormalizeBSONValue(value any) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case bson.D:
		out := make(map[string]any, len(typed))
		for _, elem := range typed {
			out[elem.Key] = NormalizeBSONValue(elem.Value)
		}
		return out
	case bson.M:
		out := make(map[string]any, len(typed))
		for key, elem := range typed {
			out[key] = NormalizeBSONValue(elem)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, elem := range typed {
			out[key] = NormalizeBSONValue(elem)
		}
		return out
	case bson.A:
		out := make([]any, len(typed))
		for idx, elem := range typed {
			out[idx] = NormalizeBSONValue(elem)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for idx, elem := range typed {
			out[idx] = NormalizeBSONValue(elem)
		}
		return out
	case bson.DateTime:
		return FormatUTCMillis(typed.Time())
	case time.Time:
		return FormatUTCMillis(typed)
	case bson.ObjectID:
		return typed.Hex()
	case bson.Decimal128:
		return typed.String()
	case float64:
		if math.IsNaN(typed) {
			return "NaN"
		}
		if math.IsInf(typed, 1) {
			return "Infinity"
		}
		if math.IsInf(typed, -1) {
			return "-Infinity"
		}
		return typed
	default:
		return value
	}
}
