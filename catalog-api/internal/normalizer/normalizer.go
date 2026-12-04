package normalizer

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const MinValidYear = 1870

// ClosedGenres is the canonical closed set of 25 movie genres.
var ClosedGenres = []string{
	"Action",
	"Adventure",
	"Animation",
	"Biography",
	"Comedy",
	"Crime",
	"Documentary",
	"Drama",
	"Family",
	"Fantasy",
	"Film-Noir",
	"History",
	"Horror",
	"Music",
	"Musical",
	"Mystery",
	"News",
	"Romance",
	"Sci-Fi",
	"Short",
	"Sport",
	"Talk-Show",
	"Thriller",
	"War",
	"Western",
}

var closedGenreSet = func() map[string]struct{} {
	genreSet := make(map[string]struct{}, len(ClosedGenres))
	for _, genre := range ClosedGenres {
		genreSet[genre] = struct{}{}
	}
	return genreSet
}()

var (
	runtimeHoursMinsRe = regexp.MustCompile(`^(\d+)\s*h(?:\s*(\d+)\s*m)?$`)
	runtimeMinsRe      = regexp.MustCompile(`^(\d+)\s*(?:min|m)?$`)
)

// IsValidGenre reports whether genre belongs to the closed 25-genre catalog.
func IsValidGenre(genre string) bool {
	_, ok := closedGenreSet[genre]
	return ok
}

// CurrentMaxYear returns the current UTC calendar year used as upper bound for movie years.
func CurrentMaxYear() int {
	return time.Now().UTC().Year()
}

// NormalizeTitle trims outer whitespace and collapses internal whitespace runs.
func NormalizeTitle(rawValue any) *string {
	text, ok := rawValue.(string)
	if !ok {
		return nil
	}
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil
	}
	joined := strings.Join(fields, " ")
	return &joined
}

// NormalizeYear normalizes movie year with fallback to released UTC year.
func NormalizeYear(rawValue any, released any, maxYear int) *int {
	if intValue, ok := asWholeInt64(rawValue); ok {
		if intValue >= MinValidYear && intValue <= int64(maxYear) {
			year := int(intValue)
			return &year
		}
		if intValue < 0 && intValue > math.MinInt64 && -intValue >= MinValidYear && -intValue <= int64(maxYear) {
			year := int(-intValue)
			return &year
		}
	} else if text, ok := rawValue.(string); ok {
		if year, found := extractFirstFourDigitYear(text, maxYear); found {
			return &year
		}
	}

	if releasedTime, ok := extractTimestamp(released); ok {
		year := releasedTime.UTC().Year()
		if year >= MinValidYear && year <= maxYear {
			return &year
		}
	}
	return nil
}

func extractFirstFourDigitYear(text string, maxYear int) (int, bool) {
	startIdx := 0
	for startIdx < len(text) {
		if text[startIdx] < '0' || text[startIdx] > '9' {
			startIdx++
			continue
		}
		endIdx := startIdx
		for endIdx < len(text) && text[endIdx] >= '0' && text[endIdx] <= '9' {
			endIdx++
		}
		if endIdx-startIdx == 4 {
			candidateYear, err := strconv.Atoi(text[startIdx:endIdx])
			if err == nil && candidateYear >= MinValidYear && candidateYear <= maxYear {
				return candidateYear, true
			}
		}
		startIdx = endIdx
	}
	return 0, false
}

// NormalizeRuntime normalizes movie runtime into strictly positive minutes.
func NormalizeRuntime(rawValue any) *int {
	if intValue, ok := asWholeInt64(rawValue); ok {
		if intValue > 0 && intValue <= math.MaxInt {
			runtimeMinutes := int(intValue)
			return &runtimeMinutes
		}
		if intValue < 0 && intValue > math.MinInt64 && -intValue <= math.MaxInt {
			runtimeMinutes := int(-intValue)
			return &runtimeMinutes
		}
		return nil
	}

	text, ok := rawValue.(string)
	if !ok {
		return nil
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if matches := runtimeHoursMinsRe.FindStringSubmatch(lower); matches != nil {
		hours, hoursErr := strconv.Atoi(matches[1])
		mins := 0
		var minsErr error
		if matches[2] != "" {
			mins, minsErr = strconv.Atoi(matches[2])
		}
		if hoursErr == nil && minsErr == nil {
			total := hours*60 + mins
			if total > 0 {
				return &total
			}
		}
		return nil
	}

	if matches := runtimeMinsRe.FindStringSubmatch(lower); matches != nil {
		mins, err := strconv.Atoi(matches[1])
		if err == nil && mins > 0 {
			return &mins
		}
	}
	return nil
}

// NormalizeGenres extracts, splits, deduplicates, and filters genres to the closed catalog.
func NormalizeGenres(rawValue any) []string {
	normalizedGenres := make([]string, 0)
	seenGenres := make(map[string]struct{})

	addFromString := func(raw string) {
		parts := strings.FieldsFunc(raw, func(separator rune) bool {
			return separator == ',' || separator == '|' || separator == '/'
		})
		for _, part := range parts {
			genreToken := strings.TrimSpace(part)
			if !IsValidGenre(genreToken) {
				continue
			}
			if _, exists := seenGenres[genreToken]; exists {
				continue
			}
			seenGenres[genreToken] = struct{}{}
			normalizedGenres = append(normalizedGenres, genreToken)
		}
	}

	switch typedValue := rawValue.(type) {
	case string:
		addFromString(typedValue)
	case []string:
		for _, text := range typedValue {
			addFromString(text)
		}
	case []any:
		for _, item := range typedValue {
			if text, ok := item.(string); ok {
				addFromString(text)
			}
		}
	case bson.A:
		for _, item := range typedValue {
			if text, ok := item.(string); ok {
				addFromString(text)
			}
		}
	}

	return normalizedGenres
}

// NormalizeIMDBRating normalizes IMDb ratings into [0.0, 10.0] rounded to 1 decimal.
func NormalizeIMDBRating(rawValue any) *float64 {
	ratingValue, ok := asFloat64(rawValue)
	if !ok || math.IsNaN(ratingValue) || math.IsInf(ratingValue, 0) {
		return nil
	}
	if ratingValue >= 0.0 && ratingValue <= 10.0 {
		rounded := math.Round(ratingValue*10.0) / 10.0
		return &rounded
	}
	if ratingValue > 10.0 && ratingValue <= 100.0 && math.Trunc(ratingValue) == ratingValue {
		rounded := math.Round((ratingValue/10.0)*10.0) / 10.0
		return &rounded
	}
	return nil
}

// NormalizeIMDBVotes normalizes IMDb vote counts into non-negative integers.
func NormalizeIMDBVotes(rawValue any) *int {
	if intValue, ok := asWholeInt64(rawValue); ok {
		if intValue >= 0 && intValue <= math.MaxInt {
			votes := int(intValue)
			return &votes
		}
		return nil
	}

	text, ok := rawValue.(string)
	if !ok {
		return nil
	}
	cleaned := strings.ReplaceAll(strings.TrimSpace(text), ",", "")
	if cleaned == "" || !isAllDigits(cleaned) {
		return nil
	}
	votes, err := strconv.Atoi(cleaned)
	if err != nil || votes < 0 {
		return nil
	}
	return &votes
}

// NormalizeReviewRating normalizes review ratings into integer range [1, 5].
func NormalizeReviewRating(rawValue any) *int {
	if intValue, ok := asWholeInt64(rawValue); ok {
		if intValue >= 1 && intValue <= 5 {
			rating := int(intValue)
			return &rating
		}
		return nil
	}
	text, ok := rawValue.(string)
	if !ok {
		return nil
	}
	trimmed := strings.TrimSpace(text)
	if len(trimmed) == 1 && trimmed[0] >= '1' && trimmed[0] <= '5' {
		rating := int(trimmed[0] - '0')
		return &rating
	}
	return nil
}

// NormalizeReviewDate parses BSON Date, epoch ms, or supported date strings into UTC.
func NormalizeReviewDate(rawValue any) *time.Time {
	parsedTime, ok := extractTimestamp(rawValue)
	if !ok {
		return nil
	}
	utcTime := parsedTime.UTC()
	return &utcTime
}

func extractTimestamp(rawValue any) (time.Time, bool) {
	switch typedValue := rawValue.(type) {
	case bson.DateTime:
		return typedValue.Time().UTC(), true
	case time.Time:
		return typedValue.UTC(), true
	case int, int32, int64, float64:
		if epochMillis, ok := asWholeInt64(typedValue); ok {
			return time.UnixMilli(epochMillis).UTC(), true
		}
		return time.Time{}, false
	case string:
		return parseDateString(typedValue)
	case bson.M:
		if rawDate, ok := typedValue["$date"]; ok {
			return extractTimestamp(rawDate)
		}
	case map[string]any:
		if rawDate, ok := typedValue["$date"]; ok {
			return extractTimestamp(rawDate)
		}
	}
	return time.Time{}, false
}

func parseDateString(raw string) (time.Time, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsedTime, err := time.Parse(layout, text); err == nil {
			return parsedTime.UTC(), true
		}
	}
	for _, layout := range []string{"2006-01-02", "02/01/2006"} {
		if parsedTime, err := time.Parse(layout, text); err == nil {
			return time.Date(parsedTime.Year(), parsedTime.Month(), parsedTime.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

func asWholeInt64(rawValue any) (int64, bool) {
	switch typedValue := rawValue.(type) {
	case int:
		return int64(typedValue), true
	case int32:
		return int64(typedValue), true
	case int64:
		return typedValue, true
	case float64:
		if math.IsNaN(typedValue) || math.IsInf(typedValue, 0) || math.Trunc(typedValue) != typedValue {
			return 0, false
		}
		if typedValue < float64(math.MinInt64) || typedValue > float64(math.MaxInt64) {
			return 0, false
		}
		return int64(typedValue), true
	case float32:
		floatValue := float64(typedValue)
		if math.IsNaN(floatValue) || math.IsInf(floatValue, 0) || math.Trunc(floatValue) != floatValue {
			return 0, false
		}
		return int64(floatValue), true
	default:
		return 0, false
	}
}

func asFloat64(rawValue any) (float64, bool) {
	switch typedValue := rawValue.(type) {
	case int:
		return float64(typedValue), true
	case int32:
		return float64(typedValue), true
	case int64:
		return float64(typedValue), true
	case float32:
		return float64(typedValue), true
	case float64:
		return typedValue, true
	case string:
		trimmed := strings.TrimSpace(typedValue)
		if trimmed == "" {
			return 0, false
		}
		parsedFloat, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, false
		}
		return parsedFloat, true
	default:
		return 0, false
	}
}

func isAllDigits(text string) bool {
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return len(text) > 0
}
