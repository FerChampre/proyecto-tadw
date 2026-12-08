package repository

import (
	"context"
	"errors"
	"regexp"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"dcic-flix26/catalog-api/internal/normalizer"
)

// BuildListMoviesFilter builds the MongoDB filter for movie catalog queries.
// Uses token-delimited regex for genres so canonical arrays and uncurated string/whitespace
// values both match during cold start without false positives (e.g., Music vs Musical).
func BuildListMoviesFilter(query, genre string) bson.M {
	filter := bson.M{}
	if query != "" {
		filter["title"] = bson.M{
			"$regex":   regexp.QuoteMeta(query),
			"$options": "i",
		}
	}
	if genre != "" {
		filter["genres"] = bson.M{
			"$regex": `(?:^|[,|/])\s*` + regexp.QuoteMeta(genre) + `\s*(?:$|[,|/])`,
		}
	}
	return filter
}

// MovieSummaryProjection projects fields needed for MovieSummary, including released
// internally so year fallback works consistently without exposing released in JSON.
func MovieSummaryProjection() bson.D {
	return bson.D{
		{Key: "_id", Value: 1},
		{Key: "title", Value: 1},
		{Key: "year", Value: 1},
		{Key: "released", Value: 1},
		{Key: "genres", Value: 1},
		{Key: "poster", Value: 1},
		{Key: "imdb.rating", Value: 1},
	}
}

// MovieDetailProjection projects only contract fields for MovieDetail.
func MovieDetailProjection() bson.D {
	return bson.D{
		{Key: "_id", Value: 1},
		{Key: "title", Value: 1},
		{Key: "year", Value: 1},
		{Key: "runtime", Value: 1},
		{Key: "genres", Value: 1},
		{Key: "plot", Value: 1},
		{Key: "fullplot", Value: 1},
		{Key: "poster", Value: 1},
		{Key: "cast", Value: 1},
		{Key: "directors", Value: 1},
		{Key: "writers", Value: 1},
		{Key: "countries", Value: 1},
		{Key: "languages", Value: 1},
		{Key: "released", Value: 1},
		{Key: "rated", Value: 1},
		{Key: "type", Value: 1},
		{Key: "imdb", Value: 1},
	}
}

// MovieListSort returns the deterministic sort order for paginated movie listings.
func MovieListSort() bson.D {
	return bson.D{
		{Key: "title", Value: 1},
		{Key: "_id", Value: 1},
	}
}

// OrderMoviesByIDs arranges mapped movie summaries to match the requested ID sequence.
func OrderMoviesByIDs(ids []bson.ObjectID, byID map[string]normalizer.MovieSummary) []normalizer.MovieSummary {
	orderedMovies := make([]normalizer.MovieSummary, 0, len(ids))
	for _, movieID := range ids {
		if summary, ok := byID[movieID.Hex()]; ok {
			orderedMovies = append(orderedMovies, summary)
		}
	}
	return orderedMovies
}

// ListMovies returns a paginated, deterministically sorted page of movie summaries.
func (repo *MongoRepository) ListMovies(ctx context.Context, filter ListMoviesFilter) (MoviesPage, error) {
	queryCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	mongoFilter := BuildListMoviesFilter(filter.Query, filter.Genre)

	total, err := repo.movies.CountDocuments(queryCtx, mongoFilter)
	if err != nil {
		return MoviesPage{}, err
	}

	skip := int64(filter.Page-1) * int64(filter.PageSize)
	findOptions := options.Find().
		SetProjection(MovieSummaryProjection()).
		SetSort(MovieListSort()).
		SetSkip(skip).
		SetLimit(int64(filter.PageSize))

	cursor, err := repo.movies.Find(queryCtx, mongoFilter, findOptions)
	if err != nil {
		return MoviesPage{}, err
	}
	defer cursor.Close(queryCtx)

	maxYear := normalizer.CurrentMaxYear()
	items := make([]normalizer.MovieSummary, 0)
	for cursor.Next(queryCtx) {
		var rawDoc bson.M
		if err := cursor.Decode(&rawDoc); err != nil {
			return MoviesPage{}, err
		}
		summary, ok := normalizer.MapMovieSummary(rawDoc, maxYear)
		if !ok {
			repo.logger.Warn("skipping movie without valid identity or title", "doc_id", rawDoc["_id"])
			continue
		}
		items = append(items, summary)
	}
	if err := cursor.Err(); err != nil {
		return MoviesPage{}, err
	}

	return MoviesPage{
		Items:    items,
		Page:     filter.Page,
		PageSize: filter.PageSize,
		Total:    total,
	}, nil
}

// GetMoviesByIDs fetches movies matching ids and returns them in the order requested.
func (repo *MongoRepository) GetMoviesByIDs(ctx context.Context, ids []bson.ObjectID) ([]normalizer.MovieSummary, error) {
	if len(ids) == 0 {
		return []normalizer.MovieSummary{}, nil
	}

	queryCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	filter := bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}
	findOptions := options.Find().SetProjection(MovieSummaryProjection())

	cursor, err := repo.movies.Find(queryCtx, filter, findOptions)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(queryCtx)

	maxYear := normalizer.CurrentMaxYear()
	byID := make(map[string]normalizer.MovieSummary, len(ids))
	for cursor.Next(queryCtx) {
		var rawDoc bson.M
		if err := cursor.Decode(&rawDoc); err != nil {
			return nil, err
		}
		summary, ok := normalizer.MapMovieSummary(rawDoc, maxYear)
		if !ok {
			repo.logger.Warn("skipping batch movie without valid identity or title", "doc_id", rawDoc["_id"])
			continue
		}
		byID[summary.ID] = summary
	}
	if err := cursor.Err(); err != nil {
		return nil, err
	}

	return OrderMoviesByIDs(ids, byID), nil
}

// GetMovieByID fetches a single movie by ObjectID and maps it to MovieDetail.
func (repo *MongoRepository) GetMovieByID(ctx context.Context, movieID bson.ObjectID) (normalizer.MovieDetail, error) {
	queryCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	var rawDoc bson.M
	err := repo.movies.FindOne(
		queryCtx,
		bson.D{{Key: "_id", Value: movieID}},
		options.FindOne().SetProjection(MovieDetailProjection()),
	).Decode(&rawDoc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return normalizer.MovieDetail{}, ErrNotFound
		}
		return normalizer.MovieDetail{}, err
	}

	detail, ok := normalizer.MapMovieDetail(rawDoc, normalizer.CurrentMaxYear())
	if !ok {
		return normalizer.MovieDetail{}, ErrNotFound
	}
	return detail, nil
}

// MovieExists reports whether a movie document with movieID exists in MongoDB.
func (repo *MongoRepository) MovieExists(ctx context.Context, movieID bson.ObjectID) (bool, error) {
	queryCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	var rawDoc bson.M
	err := repo.movies.FindOne(
		queryCtx,
		bson.D{{Key: "_id", Value: movieID}},
		options.FindOne().SetProjection(bson.D{{Key: "_id", Value: 1}}),
	).Decode(&rawDoc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
