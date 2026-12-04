package repository

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"dcic-flix26/catalog-api/internal/normalizer"
)

const (
	moviesCollection  = "movies"
	reviewsCollection = "reviews"
)

// ErrNotFound is returned when a requested document does not exist.
var ErrNotFound = errors.New("resource not found")

// ListMoviesFilter filters movie queries.
type ListMoviesFilter struct {
	Query    string
	Genre    string
	Page     int
	PageSize int
}

// MoviesPage represents a paginated list of movie summaries.
type MoviesPage struct {
	Items    []normalizer.MovieSummary
	Page     int
	PageSize int
	Total    int64
}

// ReviewsPage represents a paginated list of public reviews.
type ReviewsPage struct {
	Items    []normalizer.PublicReview
	Page     int
	PageSize int
	Total    int64
}

// ReviewUpsertInput carries validated review fields to persist in MongoDB.
type ReviewUpsertInput struct {
	MovieID     bson.ObjectID
	UserID      string
	UserName    string
	UserEmail   string
	Rating      int
	Comment     string
	SubmittedAt time.Time
}

// CatalogReader provides read and NDJSON export operations over movies and reviews.
type CatalogReader interface {
	ListMovies(ctx context.Context, filter ListMoviesFilter) (MoviesPage, error)
	GetMoviesByIDs(ctx context.Context, ids []bson.ObjectID) ([]normalizer.MovieSummary, error)
	GetMovieByID(ctx context.Context, id bson.ObjectID) (normalizer.MovieDetail, error)
	ListMovieReviews(ctx context.Context, movieID bson.ObjectID, page, pageSize int) (ReviewsPage, error)
	ListUserReviews(ctx context.Context, userID string, page, pageSize int) (ReviewsPage, error)
	StreamExportMovies(ctx context.Context, onReady func() error, emit func(normalizer.ExportMovie) error) error
	StreamExportRatings(ctx context.Context, onReady func() error, emit func(normalizer.ExportRating) error) error
}

// ReviewWriter provides movie existence checks and idempotent review persistence.
type ReviewWriter interface {
	MovieExists(ctx context.Context, movieID bson.ObjectID) (bool, error)
	UpsertReview(ctx context.Context, input ReviewUpsertInput) (bool, error)
}

// MongoRepository implements CatalogReader and ReviewWriter backed by MongoDB.
type MongoRepository struct {
	client  *mongo.Client
	movies  *mongo.Collection
	reviews *mongo.Collection
	timeout time.Duration
	logger  *slog.Logger
}

// NewMongoRepository creates a MongoDB repository with bounded server selection and op timeouts.
func NewMongoRepository(uri, databaseName string, timeout time.Duration, logger *slog.Logger) (*MongoRepository, error) {
	clientOptions := options.Client().
		ApplyURI(uri).
		SetConnectTimeout(timeout).
		SetServerSelectionTimeout(timeout)

	client, err := mongo.Connect(clientOptions)
	if err != nil {
		return nil, err
	}

	database := client.Database(databaseName)
	return &MongoRepository{
		client:  client,
		movies:  database.Collection(moviesCollection),
		reviews: database.Collection(reviewsCollection),
		timeout: timeout,
		logger:  logger,
	}, nil
}

// Close disconnects the underlying MongoDB client.
func (repo *MongoRepository) Close(ctx context.Context) error {
	return repo.client.Disconnect(ctx)
}

func (repo *MongoRepository) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if repo.timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, repo.timeout)
}
