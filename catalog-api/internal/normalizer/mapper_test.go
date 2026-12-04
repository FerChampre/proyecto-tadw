package normalizer

import (
	"encoding/json"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestMapMovieSummary_DirtyColdStartAndReleasedFallback(t *testing.T) {
	movieID, _ := bson.ObjectIDFromHex("573a13a4f29313caabd10527")
	released := bson.NewDateTimeFromTime(time.Date(2001, 6, 29, 0, 0, 0, 0, time.UTC))

	rawDoc := bson.M{
		"_id":      movieID,
		"title":    "  The   Matrix  ",
		"year":     nil,
		"released": released,
		"genres":   "Action | Sci-Fi | NotAGenre",
		"imdb":     bson.M{"rating": int32(87)},
		"tomatoes": bson.M{"viewer": 95},
	}

	summary, ok := MapMovieSummary(rawDoc, 2026)
	if !ok {
		t.Fatalf("expected mapping to succeed")
	}

	rawJSON, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}

	if decoded["id"] != "573a13a4f29313caabd10527" {
		t.Fatalf("unexpected id: %v", decoded["id"])
	}
	if decoded["title"] != "The Matrix" {
		t.Fatalf("unexpected title: %v", decoded["title"])
	}
	if decoded["year"] != float64(2001) {
		t.Fatalf("expected year 2001 from released fallback, got %v", decoded["year"])
	}
	if _, exists := decoded["released"]; exists {
		t.Fatalf("released must not be exposed in MovieSummary")
	}
	if _, exists := decoded["tomatoes"]; exists {
		t.Fatalf("tomatoes must not be exposed")
	}
	if fieldValue, exists := decoded["poster"]; !exists || fieldValue != nil {
		t.Fatalf("poster must be explicit null, got exists=%v val=%v", exists, fieldValue)
	}
	imdbObj := decoded["imdb"].(map[string]any)
	if imdbObj["rating"] != 8.7 {
		t.Fatalf("expected imdb.rating 8.7, got %v", imdbObj["rating"])
	}
}

func TestMapMovieDetail_ExplicitNullsEmptyArraysAndNoExtraFields(t *testing.T) {
	movieID, _ := bson.ObjectIDFromHex("573a13a4f29313caabd10527")
	rawDoc := bson.M{
		"_id":                movieID,
		"title":              "  Beastly",
		"year":               int32(-2011),
		"runtime":            "1h 26m",
		"genres":             bson.A{" Drama ", "Fantasy", "Drama"},
		"plot":               "A modern take.",
		"type":               "movie",
		"imdb":               bson.M{"id": int32(1152398), "rating": "5.6", "votes": "65,432"},
		"awards":             bson.M{"wins": 1},
		"tomatoes":           bson.M{},
		"metacritic":         40,
		"lastupdated":        "2015-08-18",
		"num_mflix_comments": 5,
	}

	detail, ok := MapMovieDetail(rawDoc, 2026)
	if !ok {
		t.Fatalf("expected detail mapping to succeed")
	}

	rawJSON, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}

	for _, forbidden := range []string{"awards", "tomatoes", "metacritic", "lastupdated", "num_mflix_comments"} {
		if _, exists := decoded[forbidden]; exists {
			t.Fatalf("out-of-contract field %q must not be exposed", forbidden)
		}
	}
	for _, nullField := range []string{"fullplot", "poster", "released", "rated"} {
		if fieldValue, exists := decoded[nullField]; !exists || fieldValue != nil {
			t.Fatalf("expected explicit null for %q, got exists=%v val=%v", nullField, exists, fieldValue)
		}
	}
	for _, arrField := range []string{"cast", "directors", "writers", "countries", "languages"} {
		arrayValue, ok := decoded[arrField].([]any)
		if !ok || len(arrayValue) != 0 {
			t.Fatalf("expected empty array for %q, got %#v", arrField, decoded[arrField])
		}
	}
	if decoded["runtime"] != float64(86) || decoded["year"] != float64(2011) {
		t.Fatalf("unexpected runtime/year: %v / %v", decoded["runtime"], decoded["year"])
	}
	imdb := decoded["imdb"].(map[string]any)
	if imdb["id"] != float64(1152398) || imdb["rating"] != 5.6 || imdb["votes"] != float64(65432) {
		t.Fatalf("unexpected imdb: %v", imdb)
	}
}

func TestMapPublicReview_LeavesCommentUntouchedAndOmitsEmail(t *testing.T) {
	reviewID, _ := bson.ObjectIDFromHex("6af3753e68313c9a2da138a5")
	movieID, _ := bson.ObjectIDFromHex("573a1397f29313caabce8475")

	rawDoc := bson.M{
		"_id":        reviewID,
		"movie_id":   movieID,
		"user_id":    "usr_0937",
		"user_name":  "Leo Roberts",
		"user_email": "secret@example.com",
		"rating":     int32(999),
		"comment":    "asdf",
		"date":       int64(1707057516000),
	}

	review, ok := MapPublicReview(rawDoc)
	if !ok {
		t.Fatalf("expected review mapping to succeed")
	}

	rawJSON, err := json.Marshal(review)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}

	if _, exists := decoded["user_email"]; exists {
		t.Fatalf("user_email must never be exposed")
	}
	if fieldValue, exists := decoded["rating"]; !exists || fieldValue != nil {
		t.Fatalf("out of range rating should map to explicit null, got %v", decoded["rating"])
	}
	if fieldValue, exists := decoded["rating_source"]; !exists || fieldValue != nil {
		t.Fatalf("missing rating_source should map to explicit null, got %v", decoded["rating_source"])
	}
	if decoded["comment"] != "asdf" {
		t.Fatalf("comment must remain untouched, got %v", decoded["comment"])
	}
	if decoded["date"] != "2024-02-04T14:38:36Z" {
		t.Fatalf("unexpected date: %v", decoded["date"])
	}
}

func TestMapExportMovie_NoReleasedAndReleasedFallback(t *testing.T) {
	movieID, _ := bson.ObjectIDFromHex("573a13a4f29313caabd10527")
	rawDoc := bson.M{
		"_id":      movieID,
		"title":    "Exported Movie",
		"year":     "circa 2013",
		"released": bson.NewDateTimeFromTime(time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC)),
		"genres":   "Drama, Crime",
		"plot":     "Plot text",
		"type":     "movie",
		"imdb":     bson.M{"rating": 7.5, "votes": "1,208"},
	}

	exportedMovie, ok := MapExportMovie(rawDoc, 2026)
	if !ok {
		t.Fatalf("expected export movie mapping to succeed")
	}
	rawJSON, _ := json.Marshal(exportedMovie)
	var decoded map[string]any
	_ = json.Unmarshal(rawJSON, &decoded)

	if _, exists := decoded["released"]; exists {
		t.Fatalf("released must not be present in ExportMovie")
	}
	if decoded["year"] != float64(2013) {
		t.Fatalf("expected year 2013, got %v", decoded["year"])
	}
}
