package repository

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"dcic-flix26/catalog-api/internal/normalizer"
)

// PublicReviewProjection excludes user_email at the database projection layer.
func PublicReviewProjection() bson.D {
	return bson.D{
		{Key: "user_email", Value: 0},
	}
}

// ReviewSort orders reviews by date descending (nulls naturally last) with _id tie-break.
func ReviewSort() bson.D {
	return bson.D{
		{Key: "date", Value: -1},
		{Key: "_id", Value: -1},
	}
}

// ListMovieReviews returns paginated public reviews for an existing movie.
func (repo *MongoRepository) ListMovieReviews(ctx context.Context, movieID bson.ObjectID, page, pageSize int) (ReviewsPage, error) {
	exists, err := repo.MovieExists(ctx, movieID)
	if err != nil {
		return ReviewsPage{}, err
	}
	if !exists {
		return ReviewsPage{}, ErrNotFound
	}

	return repo.listReviewsByFilter(ctx, bson.D{{Key: "movie_id", Value: movieID}}, page, pageSize)
}

// ListUserReviews returns paginated public reviews written by userID.
func (repo *MongoRepository) ListUserReviews(ctx context.Context, userID string, page, pageSize int) (ReviewsPage, error) {
	return repo.listReviewsByFilter(ctx, bson.D{{Key: "user_id", Value: userID}}, page, pageSize)
}

func (repo *MongoRepository) listReviewsByFilter(ctx context.Context, filter bson.D, page, pageSize int) (ReviewsPage, error) {
	queryCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	total, err := repo.reviews.CountDocuments(queryCtx, filter)
	if err != nil {
		return ReviewsPage{}, err
	}

	skip := int64(page-1) * int64(pageSize)
	findOptions := options.Find().
		SetProjection(PublicReviewProjection()).
		SetSort(ReviewSort()).
		SetSkip(skip).
		SetLimit(int64(pageSize))

	cursor, err := repo.reviews.Find(queryCtx, filter, findOptions)
	if err != nil {
		return ReviewsPage{}, err
	}
	defer cursor.Close(queryCtx)

	items := make([]normalizer.PublicReview, 0)
	for cursor.Next(queryCtx) {
		var rawDoc bson.M
		if err := cursor.Decode(&rawDoc); err != nil {
			return ReviewsPage{}, err
		}
		review, ok := normalizer.MapPublicReview(rawDoc)
		if !ok {
			repo.logger.Warn("skipping review without valid identity", "doc_id", rawDoc["_id"])
			continue
		}
		items = append(items, review)
	}
	if err := cursor.Err(); err != nil {
		return ReviewsPage{}, err
	}

	return ReviewsPage{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
	}, nil
}
