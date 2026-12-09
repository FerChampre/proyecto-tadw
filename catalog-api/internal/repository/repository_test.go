package repository

import (
	"reflect"
	"regexp"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"dcic-flix26/catalog-api/internal/normalizer"
)

func TestBuildListMoviesFilter(t *testing.T) {
	empty := BuildListMoviesFilter("", "")
	if len(empty) != 0 {
		t.Fatalf("expected empty filter, got %v", empty)
	}

	filter := BuildListMoviesFilter("a+b.(c)*", "Sci-Fi")
	genreFilter, ok := filter["genres"].(bson.M)
	if !ok {
		t.Fatalf("expected tolerant genre filter bson.M, got %T", filter["genres"])
	}
	genrePattern, ok := genreFilter["$regex"].(string)
	if !ok {
		t.Fatalf("expected genre $regex string, got %T", genreFilter["$regex"])
	}
	re := regexp.MustCompile(genrePattern)
	for _, matching := range []string{"Sci-Fi", " Drama , Sci-Fi ", "Action|Sci-Fi", "Drama / Sci-Fi / Thriller"} {
		if !re.MatchString(matching) {
			t.Fatalf("expected genre regex %q to match %q", genrePattern, matching)
		}
	}
	for _, nonMatching := range []string{"Sci-Fiction", "Comedy, Drama", "SciFi"} {
		if re.MatchString(nonMatching) {
			t.Fatalf("expected genre regex %q NOT to match %q", genrePattern, nonMatching)
		}
	}

	musicFilter := BuildListMoviesFilter("", "Music")["genres"].(bson.M)["$regex"].(string)
	musicRe := regexp.MustCompile(musicFilter)
	if !musicRe.MatchString("Documentary | Music") || musicRe.MatchString("Documentary, Musical") {
		t.Fatalf("unexpected Music boundary matching for %q", musicFilter)
	}
	titleFilter, ok := filter["title"].(bson.M)
	if !ok {
		t.Fatalf("expected title regex bson.M, got %T", filter["title"])
	}
	if titleFilter["$regex"] != `a\+b\.\(c\)\*` {
		t.Fatalf("expected escaped regex, got %v", titleFilter["$regex"])
	}
	if titleFilter["$options"] != "i" {
		t.Fatalf("expected case-insensitive option, got %v", titleFilter["$options"])
	}
}

func TestProjectionsAndSortContracts(t *testing.T) {
	summaryProjection := docToMap(MovieSummaryProjection())
	if summaryProjection["released"] != 1 {
		t.Fatalf("MovieSummaryProjection must project released: 1 internally for year fallback")
	}
	if summaryProjection["imdb.rating"] != 1 {
		t.Fatalf("MovieSummaryProjection must project imdb.rating")
	}

	exportMovieProjection := docToMap(ExportMovieProjection())
	if exportMovieProjection["released"] != 1 {
		t.Fatalf("ExportMovieProjection must project released: 1 internally for year fallback")
	}

	exportRatingProjection := docToMap(ExportRatingProjection())
	if exportRatingProjection["_id"] != 0 || exportRatingProjection["user_id"] != 1 || exportRatingProjection["movie_id"] != 1 || exportRatingProjection["rating"] != 1 || exportRatingProjection["date"] != 1 {
		t.Fatalf("unexpected ExportRatingProjection: %v", exportRatingProjection)
	}
	if _, exists := exportRatingProjection["user_email"]; exists {
		t.Fatalf("ExportRatingProjection must not project user_email")
	}

	reviewProjection := docToMap(PublicReviewProjection())
	if reviewProjection["user_email"] != 0 {
		t.Fatalf("PublicReviewProjection must explicitly exclude user_email")
	}

	if !reflect.DeepEqual(MovieListSort(), bson.D{{Key: "title", Value: 1}, {Key: "_id", Value: 1}}) {
		t.Fatalf("unexpected MovieListSort: %v", MovieListSort())
	}
	if !reflect.DeepEqual(ReviewSort(), bson.D{{Key: "date", Value: -1}, {Key: "_id", Value: -1}}) {
		t.Fatalf("unexpected ReviewSort: %v", ReviewSort())
	}
}

func TestOrderMoviesByIDs(t *testing.T) {
	movieIDA, _ := bson.ObjectIDFromHex("573a13a4f29313caabd10527")
	missingMovieID, _ := bson.ObjectIDFromHex("573a13a4f29313caabd99999")
	movieIDB, _ := bson.ObjectIDFromHex("573a1397f29313caabce8475")

	byID := map[string]normalizer.MovieSummary{
		movieIDA.Hex(): {ID: movieIDA.Hex(), Title: "Movie A"},
		movieIDB.Hex(): {ID: movieIDB.Hex(), Title: "Movie B"},
	}

	ordered := OrderMoviesByIDs([]bson.ObjectID{movieIDB, missingMovieID, movieIDA}, byID)
	if len(ordered) != 2 || ordered[0].ID != movieIDB.Hex() || ordered[1].ID != movieIDA.Hex() {
		t.Fatalf("unexpected order/filtering: %+v", ordered)
	}
}

func TestBuildUpsertReviewPipeline(t *testing.T) {
	movieID, _ := bson.ObjectIDFromHex("573a13a4f29313caabd10527")
	submittedAt := time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)

	pipeline := BuildUpsertReviewPipeline(ReviewUpsertInput{
		MovieID:     movieID,
		UserID:      "usr_0042",
		UserName:    "Alice",
		UserEmail:   "alice@example.com",
		Rating:      5,
		Comment:     "Great film",
		SubmittedAt: submittedAt,
	})

	if len(pipeline) != 1 {
		t.Fatalf("expected single-stage pipeline, got %d stages", len(pipeline))
	}
	stage := pipeline[0]
	if len(stage) != 1 || stage[0].Key != "$replaceWith" {
		t.Fatalf("expected $replaceWith stage, got %#v", pipeline[0])
	}

	condWrapper := docToMap(stage[0].Value.(bson.D))
	cond := docToMap(condWrapper["$cond"].(bson.D))
	if cond["else"] != "$$ROOT" {
		t.Fatalf("expected else branch $$ROOT, got %v", cond["else"])
	}

	thenDoc := docToMap(cond["then"].(bson.D))
	if thenDoc["rating_source"] != "user" {
		t.Fatalf("expected rating_source=user, got %v", thenDoc["rating_source"])
	}
	if thenDoc["user_email"] != "alice@example.com" {
		t.Fatalf("expected user_email persisted in Mongo document")
	}
	if thenDoc["date"] != bson.NewDateTimeFromTime(submittedAt) {
		t.Fatalf("expected UTC BSON DateTime, got %v", thenDoc["date"])
	}

	ifNullDoc := docToMap(thenDoc["_id"].(bson.D))
	if args, ok := ifNullDoc["$ifNull"].(bson.A); !ok || len(args) != 2 || args[0] != "$_id" || args[1] != "$$REMOVE" {
		t.Fatalf("expected $_id/$REMOVE fallback on _id, got %#v", thenDoc["_id"])
	}
}

func TestIsStoredReviewCurrent(t *testing.T) {
	submittedAt := time.Date(2026, 12, 1, 15, 30, 0, 123_456_000, time.UTC)
	input := ReviewUpsertInput{
		Rating:      5,
		SubmittedAt: submittedAt,
	}

	exactDate := bson.NewDateTimeFromTime(submittedAt)
	truncatedDate := bson.NewDateTimeFromTime(submittedAt.Truncate(time.Millisecond))
	newerDate := bson.NewDateTimeFromTime(submittedAt.Add(time.Millisecond))

	if !IsStoredReviewCurrent(&exactDate, 5, input) {
		t.Fatalf("expected exact stored review state to match")
	}
	if !IsStoredReviewCurrent(&truncatedDate, 5, input) {
		t.Fatalf("expected millisecond-truncated stored date to match")
	}
	if IsStoredReviewCurrent(&newerDate, 5, input) {
		t.Fatalf("expected newer stored date not to match stale delivery")
	}
	if IsStoredReviewCurrent(&exactDate, 4, input) {
		t.Fatalf("expected same timestamp with different rating not to match")
	}
	if IsStoredReviewCurrent(nil, 5, input) {
		t.Fatalf("expected nil stored date not to match")
	}
}

func docToMap(doc bson.D) map[string]any {
	resultMap := make(map[string]any, len(doc))
	for _, element := range doc {
		resultMap[element.Key] = element.Value
	}
	return resultMap
}
