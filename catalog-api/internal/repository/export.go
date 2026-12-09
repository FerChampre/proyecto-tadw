package repository

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"dcic-flix26/catalog-api/internal/normalizer"
)

const exportBatchSize int32 = 500

// ExportMovieProjection projects fields for /v1/export/movies plus released internally
// for year fallback without exposing released in JSON.
func ExportMovieProjection() bson.D {
	return bson.D{
		{Key: "_id", Value: 1},
		{Key: "title", Value: 1},
		{Key: "year", Value: 1},
		{Key: "released", Value: 1},
		{Key: "genres", Value: 1},
		{Key: "directors", Value: 1},
		{Key: "cast", Value: 1},
		{Key: "writers", Value: 1},
		{Key: "countries", Value: 1},
		{Key: "languages", Value: 1},
		{Key: "plot", Value: 1},
		{Key: "imdb.rating", Value: 1},
		{Key: "imdb.votes", Value: 1},
		{Key: "type", Value: 1},
	}
}

// ExportRatingProjection projects strictly user_id, movie_id, rating, and date.
func ExportRatingProjection() bson.D {
	return bson.D{
		{Key: "_id", Value: 0},
		{Key: "user_id", Value: 1},
		{Key: "movie_id", Value: 1},
		{Key: "rating", Value: 1},
		{Key: "date", Value: 1},
	}
}

// StreamExportMovies streams curated movies bound directly to the HTTP request context.
func (repo *MongoRepository) StreamExportMovies(ctx context.Context, onReady func() error, emit func(normalizer.ExportMovie) error) error {
	findOptions := options.Find().
		SetProjection(ExportMovieProjection()).
		SetBatchSize(exportBatchSize)

	cursor, err := repo.movies.Find(ctx, bson.D{}, findOptions)
	if err != nil {
		return err
	}
	defer cursor.Close(context.Background())

	if onReady != nil {
		if err := onReady(); err != nil {
			return err
		}
	}

	maxYear := normalizer.CurrentMaxYear()
	for cursor.Next(ctx) {
		var rawDoc bson.M
		if err := cursor.Decode(&rawDoc); err != nil {
			return err
		}
		movie, ok := normalizer.MapExportMovie(rawDoc, maxYear)
		if !ok {
			repo.logger.Warn("skipping export movie without valid identity or title", "doc_id", rawDoc["_id"])
			continue
		}
		if err := emit(movie); err != nil {
			return err
		}
	}
	return cursor.Err()
}

// StreamExportRatings streams curated ratings bound directly to the HTTP request context.
func (repo *MongoRepository) StreamExportRatings(ctx context.Context, onReady func() error, emit func(normalizer.ExportRating) error) error {
	findOptions := options.Find().
		SetProjection(ExportRatingProjection()).
		SetBatchSize(exportBatchSize)

	cursor, err := repo.reviews.Find(ctx, bson.D{}, findOptions)
	if err != nil {
		return err
	}
	defer cursor.Close(context.Background())

	if onReady != nil {
		if err := onReady(); err != nil {
			return err
		}
	}

	for cursor.Next(ctx) {
		var rawDoc bson.M
		if err := cursor.Decode(&rawDoc); err != nil {
			return err
		}
		rating, ok := normalizer.MapExportRating(rawDoc)
		if !ok {
			repo.logger.Warn("skipping export rating without valid identity", "movie_id", rawDoc["movie_id"], "user_id", rawDoc["user_id"])
			continue
		}
		if err := emit(rating); err != nil {
			return err
		}
	}
	return cursor.Err()
}
