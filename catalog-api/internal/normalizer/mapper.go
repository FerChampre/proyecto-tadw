package normalizer

import (
	"math"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MapMovieSummary converts a raw Mongo movie document to MovieSummary without exposing released.
func MapMovieSummary(rawDoc bson.M, maxYear int) (MovieSummary, bool) {
	movieIDHex, ok := extractObjectIDHex(rawDoc["_id"])
	if !ok {
		return MovieSummary{}, false
	}
	title := NormalizeTitle(rawDoc["title"])
	if title == nil {
		return MovieSummary{}, false
	}

	imdbDoc := asDoc(rawDoc["imdb"])
	return MovieSummary{
		ID:     movieIDHex,
		Title:  *title,
		Year:   NormalizeYear(rawDoc["year"], rawDoc["released"], maxYear),
		Genres: NormalizeGenres(rawDoc["genres"]),
		Poster: stringPtr(rawDoc["poster"]),
		IMDB: MovieSummaryIMDB{
			Rating: NormalizeIMDBRating(imdbDoc["rating"]),
		},
	}, true
}

// MapMovieDetail converts a raw Mongo movie document to MovieDetail.
func MapMovieDetail(rawDoc bson.M, maxYear int) (MovieDetail, bool) {
	movieIDHex, ok := extractObjectIDHex(rawDoc["_id"])
	if !ok {
		return MovieDetail{}, false
	}
	title := NormalizeTitle(rawDoc["title"])
	if title == nil {
		return MovieDetail{}, false
	}

	imdbDoc := asDoc(rawDoc["imdb"])
	var imdbID *int
	if intValue, ok := asWholeInt64(imdbDoc["id"]); ok && intValue >= 0 && intValue <= math.MaxInt {
		imdbIDValue := int(intValue)
		imdbID = &imdbIDValue
	}

	return MovieDetail{
		ID:        movieIDHex,
		Title:     *title,
		Year:      NormalizeYear(rawDoc["year"], rawDoc["released"], maxYear),
		Runtime:   NormalizeRuntime(rawDoc["runtime"]),
		Genres:    NormalizeGenres(rawDoc["genres"]),
		Plot:      stringOrEmpty(rawDoc["plot"]),
		Fullplot:  stringPtr(rawDoc["fullplot"]),
		Poster:    stringPtr(rawDoc["poster"]),
		Cast:      stringSlice(rawDoc["cast"]),
		Directors: stringSlice(rawDoc["directors"]),
		Writers:   stringSlice(rawDoc["writers"]),
		Countries: stringSlice(rawDoc["countries"]),
		Languages: stringSlice(rawDoc["languages"]),
		Released:  formatTimestampPtr(rawDoc["released"]),
		Rated:     stringPtr(rawDoc["rated"]),
		Type:      stringOrEmpty(rawDoc["type"]),
		IMDB: MovieDetailIMDB{
			ID:     imdbID,
			Rating: NormalizeIMDBRating(imdbDoc["rating"]),
			Votes:  NormalizeIMDBVotes(imdbDoc["votes"]),
		},
	}, true
}

// MapPublicReview converts a raw Mongo review document to PublicReview.
// It leaves comment untransformed and never reads or exposes user_email.
func MapPublicReview(rawDoc bson.M) (PublicReview, bool) {
	reviewIDHex, ok := extractObjectIDHex(rawDoc["_id"])
	if !ok {
		return PublicReview{}, false
	}
	movieIDHex, ok := extractObjectIDHex(rawDoc["movie_id"])
	if !ok {
		return PublicReview{}, false
	}

	return PublicReview{
		ID:           reviewIDHex,
		MovieID:      movieIDHex,
		UserID:       stringOrEmpty(rawDoc["user_id"]),
		UserName:     stringOrEmpty(rawDoc["user_name"]),
		Rating:       NormalizeReviewRating(rawDoc["rating"]),
		RatingSource: stringPtr(rawDoc["rating_source"]),
		Comment:      rawStringPtr(rawDoc["comment"]),
		Date:         formatDatePtr(NormalizeReviewDate(rawDoc["date"])),
	}, true
}

// MapExportMovie converts a raw Mongo movie document to ExportMovie without exposing released.
func MapExportMovie(rawDoc bson.M, maxYear int) (ExportMovie, bool) {
	movieIDHex, ok := extractObjectIDHex(rawDoc["_id"])
	if !ok {
		return ExportMovie{}, false
	}
	title := NormalizeTitle(rawDoc["title"])
	if title == nil {
		return ExportMovie{}, false
	}

	imdbDoc := asDoc(rawDoc["imdb"])
	return ExportMovie{
		ID:        movieIDHex,
		Title:     *title,
		Year:      NormalizeYear(rawDoc["year"], rawDoc["released"], maxYear),
		Genres:    NormalizeGenres(rawDoc["genres"]),
		Directors: stringSlice(rawDoc["directors"]),
		Cast:      stringSlice(rawDoc["cast"]),
		Writers:   stringSlice(rawDoc["writers"]),
		Countries: stringSlice(rawDoc["countries"]),
		Languages: stringSlice(rawDoc["languages"]),
		Plot:      stringOrEmpty(rawDoc["plot"]),
		IMDB: ExportMovieIMDB{
			Rating: NormalizeIMDBRating(imdbDoc["rating"]),
			Votes:  NormalizeIMDBVotes(imdbDoc["votes"]),
		},
		Type: stringOrEmpty(rawDoc["type"]),
	}, true
}

// MapExportRating converts a raw Mongo review document to ExportRating.
func MapExportRating(rawDoc bson.M) (ExportRating, bool) {
	movieIDHex, ok := extractObjectIDHex(rawDoc["movie_id"])
	if !ok {
		return ExportRating{}, false
	}
	userID := stringOrEmpty(rawDoc["user_id"])
	if userID == "" {
		return ExportRating{}, false
	}

	return ExportRating{
		UserID:  userID,
		MovieID: movieIDHex,
		Rating:  NormalizeReviewRating(rawDoc["rating"]),
		Date:    formatDatePtr(NormalizeReviewDate(rawDoc["date"])),
	}, true
}

func extractObjectIDHex(rawValue any) (string, bool) {
	switch typedValue := rawValue.(type) {
	case bson.ObjectID:
		if typedValue.IsZero() {
			return "", false
		}
		return typedValue.Hex(), true
	case string:
		objectID, err := bson.ObjectIDFromHex(typedValue)
		if err != nil {
			return "", false
		}
		return objectID.Hex(), true
	default:
		return "", false
	}
}

func asDoc(rawValue any) bson.M {
	switch typedValue := rawValue.(type) {
	case bson.M:
		return typedValue
	case map[string]any:
		return bson.M(typedValue)
	case bson.D:
		docMap := make(bson.M, len(typedValue))
		for _, element := range typedValue {
			docMap[element.Key] = element.Value
		}
		return docMap
	default:
		return bson.M{}
	}
}

func stringOrEmpty(rawValue any) string {
	text, ok := rawValue.(string)
	if !ok {
		return ""
	}
	return text
}

func stringPtr(rawValue any) *string {
	text, ok := rawValue.(string)
	if !ok {
		return nil
	}
	return &text
}

func rawStringPtr(rawValue any) *string {
	text, ok := rawValue.(string)
	if !ok {
		return nil
	}
	return &text
}

func stringSlice(rawValue any) []string {
	result := make([]string, 0)
	switch typedValue := rawValue.(type) {
	case []string:
		for _, text := range typedValue {
			result = append(result, text)
		}
	case []any:
		for _, item := range typedValue {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
	case bson.A:
		for _, item := range typedValue {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
	}
	return result
}

func formatTimestampPtr(rawValue any) *string {
	timestamp, ok := extractTimestamp(rawValue)
	if !ok {
		return nil
	}
	formatted := timestamp.UTC().Format(time.RFC3339)
	return &formatted
}

func formatDatePtr(timestamp *time.Time) *string {
	if timestamp == nil {
		return nil
	}
	formatted := timestamp.UTC().Format(time.RFC3339)
	return &formatted
}
