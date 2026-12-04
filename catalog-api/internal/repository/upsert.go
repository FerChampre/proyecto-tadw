package repository

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// BuildUpsertReviewPipeline builds a single-stage $replaceWith conditional pipeline
// that inserts or updates only when no review exists, date is missing/null, or date < submitted_at.
func BuildUpsertReviewPipeline(input ReviewUpsertInput) mongo.Pipeline {
	submittedAt := bson.NewDateTimeFromTime(input.SubmittedAt.UTC())

	shouldUpdate := bson.D{{
		Key: "$or",
		Value: bson.A{
			bson.D{{Key: "$eq", Value: bson.A{bson.D{{Key: "$type", Value: "$date"}}, "missing"}}},
			bson.D{{Key: "$eq", Value: bson.A{"$date", nil}}},
			bson.D{{Key: "$lt", Value: bson.A{"$date", submittedAt}}},
		},
	}}

	canonicalDoc := bson.D{
		{Key: "_id", Value: bson.D{{Key: "$ifNull", Value: bson.A{"$_id", "$$REMOVE"}}}},
		{Key: "movie_id", Value: input.MovieID},
		{Key: "user_id", Value: input.UserID},
		{Key: "user_name", Value: input.UserName},
		{Key: "user_email", Value: input.UserEmail},
		{Key: "rating", Value: input.Rating},
		{Key: "rating_source", Value: "user"},
		{Key: "comment", Value: input.Comment},
		{Key: "date", Value: submittedAt},
	}

	replaceStage := bson.D{{
		Key: "$replaceWith",
		Value: bson.D{{
			Key: "$cond",
			Value: bson.D{
				{Key: "if", Value: shouldUpdate},
				{Key: "then", Value: canonicalDoc},
				{Key: "else", Value: "$$ROOT"},
			},
		}},
	}}

	return mongo.Pipeline{replaceStage}
}

// UpsertReview atomically inserts or updates a review by (user_id, movie_id),
// returning true only if a document was inserted or modified.
func (repo *MongoRepository) UpsertReview(ctx context.Context, input ReviewUpsertInput) (bool, error) {
	queryCtx, cancel := repo.withTimeout(ctx)
	defer cancel()

	filter := bson.D{
		{Key: "user_id", Value: input.UserID},
		{Key: "movie_id", Value: input.MovieID},
	}
	pipeline := BuildUpsertReviewPipeline(input)

	updateResult, err := repo.reviews.UpdateOne(queryCtx, filter, pipeline, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return false, err
	}

	return updateResult.UpsertedCount > 0 || updateResult.ModifiedCount > 0, nil
}
