package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// ParseCurationChangeEvent parses and validates a curation.change_applied JSON payload
// field-by-field while preserving integer vs float types in before/after.
func ParseCurationChangeEvent(body []byte) (AuditRecord, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	var rawRoot any
	if err := decoder.Decode(&rawRoot); err != nil {
		return AuditRecord{}, fmt.Errorf("invalid JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return AuditRecord{}, fmt.Errorf("unexpected trailing JSON data")
	}

	rootMap, ok := rawRoot.(map[string]any)
	if !ok {
		return AuditRecord{}, fmt.Errorf("payload must be a JSON object")
	}

	if err := validateSchemaVersion(rootMap["schema_version"]); err != nil {
		return AuditRecord{}, err
	}

	recordRaw, exists := rootMap["record"]
	if !exists || recordRaw == nil {
		return AuditRecord{}, fmt.Errorf("missing record object")
	}
	recordMap, ok := recordRaw.(map[string]any)
	if !ok {
		return AuditRecord{}, fmt.Errorf("record must be a JSON object")
	}

	recordID, err := requiredStringField(recordMap, "record_id")
	if err != nil {
		return AuditRecord{}, err
	}
	if !IsValidCanonicalUUID(recordID) {
		return AuditRecord{}, fmt.Errorf("invalid record_id %q", recordID)
	}

	category, err := requiredStringField(recordMap, "category")
	if err != nil {
		return AuditRecord{}, err
	}
	if !IsValidCategory(category) {
		return AuditRecord{}, fmt.Errorf("invalid category %q", category)
	}

	action, err := requiredStringField(recordMap, "action")
	if err != nil {
		return AuditRecord{}, err
	}
	if !IsValidAction(action) {
		return AuditRecord{}, fmt.Errorf("invalid action %q", action)
	}

	collection, err := requiredStringField(recordMap, "collection")
	if err != nil {
		return AuditRecord{}, err
	}
	if !IsValidCollection(collection) {
		return AuditRecord{}, fmt.Errorf("invalid collection %q", collection)
	}

	documentID, err := requiredStringField(recordMap, "document_id")
	if err != nil {
		return AuditRecord{}, err
	}
	if !IsValidHexID(documentID) {
		return AuditRecord{}, fmt.Errorf("invalid document_id %q", documentID)
	}

	fieldPtr, err := optionalNonEmptyStringField(recordMap, "field")
	if err != nil {
		return AuditRecord{}, err
	}

	source, err := requiredStringField(recordMap, "source")
	if err != nil {
		return AuditRecord{}, err
	}
	if !IsValidSource(source) {
		return AuditRecord{}, fmt.Errorf("invalid source %q", source)
	}

	justificationPtr, err := optionalStringField(recordMap, "justification")
	if err != nil {
		return AuditRecord{}, err
	}
	if source == "llm" && (justificationPtr == nil || strings.TrimSpace(*justificationPtr) == "") {
		return AuditRecord{}, fmt.Errorf("justification is required when source is llm")
	}

	// Optional: stored as received (null when missing). Only its type is checked, so a
	// record without it is still valid.
	llmInputPtr, err := optionalStringField(recordMap, "llm_input")
	if err != nil {
		return AuditRecord{}, err
	}

	occurredAtRaw, err := requiredStringField(recordMap, "occurred_at")
	if err != nil {
		return AuditRecord{}, err
	}
	occurredAt, err := ParseRFC3339UTC(occurredAtRaw)
	if err != nil {
		return AuditRecord{}, fmt.Errorf("invalid occurred_at %q: %w", occurredAtRaw, err)
	}

	beforeVal, err := convertJSONValue(recordMap["before"])
	if err != nil {
		return AuditRecord{}, fmt.Errorf("invalid before value: %w", err)
	}
	afterVal, err := convertJSONValue(recordMap["after"])
	if err != nil {
		return AuditRecord{}, fmt.Errorf("invalid after value: %w", err)
	}

	return AuditRecord{
		RecordID:      recordID,
		Category:      category,
		Action:        action,
		Collection:    collection,
		DocumentID:    documentID,
		Field:         fieldPtr,
		Before:        beforeVal,
		After:         afterVal,
		Source:        source,
		Justification: justificationPtr,
		LLMInput:      llmInputPtr,
		OccurredAt:    occurredAt,
	}, nil
}

func validateSchemaVersion(raw any) error {
	num, ok := raw.(json.Number)
	if !ok {
		return fmt.Errorf("schema_version must be integer 1")
	}
	rawText := num.String()
	if strings.ContainsAny(rawText, ".eE") {
		return fmt.Errorf("schema_version must be integer 1")
	}
	parsed, err := strconv.ParseInt(rawText, 10, 64)
	if err != nil || parsed != 1 {
		return fmt.Errorf("unsupported schema_version %q", rawText)
	}
	return nil
}

func requiredStringField(obj map[string]any, key string) (string, error) {
	raw, exists := obj[key]
	if !exists || raw == nil {
		return "", fmt.Errorf("missing %s", key)
	}
	str, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return str, nil
}

func optionalStringField(obj map[string]any, key string) (*string, error) {
	raw, exists := obj[key]
	if !exists || raw == nil {
		return nil, nil
	}
	str, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("%s must be a string or null", key)
	}
	return &str, nil
}

func optionalNonEmptyStringField(obj map[string]any, key string) (*string, error) {
	ptr, err := optionalStringField(obj, key)
	if err != nil || ptr == nil {
		return ptr, err
	}
	if strings.TrimSpace(*ptr) == "" {
		return nil, fmt.Errorf("%s must not be empty when provided", key)
	}
	return ptr, nil
}

func convertJSONValue(value any) (any, error) {
	switch typed := value.(type) {
	case nil, bool, string:
		return typed, nil
	case json.Number:
		return convertJSONNumber(typed)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, elem := range typed {
			converted, err := convertJSONValue(elem)
			if err != nil {
				return nil, err
			}
			out[key] = converted
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for idx, elem := range typed {
			converted, err := convertJSONValue(elem)
			if err != nil {
				return nil, err
			}
			out[idx] = converted
		}
		return out, nil
	default:
		return typed, nil
	}
}

func convertJSONNumber(num json.Number) (any, error) {
	raw := num.String()
	if !strings.ContainsAny(raw, ".eE") {
		if intVal, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return intVal, nil
		}
	}
	floatVal, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(floatVal) || math.IsInf(floatVal, 0) {
		return nil, fmt.Errorf("invalid number %q", raw)
	}
	return floatVal, nil
}
