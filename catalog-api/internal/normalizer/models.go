package normalizer

// MovieSummaryIMDB is the embedded imdb subdocument for list views.
type MovieSummaryIMDB struct {
	Rating *float64 `json:"rating"`
}

// MovieSummary matches the canonical MovieSummary view (01-modelo-canonico.md §4).
type MovieSummary struct {
	ID     string           `json:"id"`
	Title  string           `json:"title"`
	Year   *int             `json:"year"`
	Genres []string         `json:"genres"`
	Poster *string          `json:"poster"`
	IMDB   MovieSummaryIMDB `json:"imdb"`
}

// MovieDetailIMDB is the embedded imdb subdocument for movie detail views.
type MovieDetailIMDB struct {
	ID     *int     `json:"id"`
	Rating *float64 `json:"rating"`
	Votes  *int     `json:"votes"`
}

// MovieDetail matches the canonical MovieDetail view (01-modelo-canonico.md §3.1, §4).
type MovieDetail struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	Year      *int            `json:"year"`
	Runtime   *int            `json:"runtime"`
	Genres    []string        `json:"genres"`
	Plot      string          `json:"plot"`
	Fullplot  *string         `json:"fullplot"`
	Poster    *string         `json:"poster"`
	Cast      []string        `json:"cast"`
	Directors []string        `json:"directors"`
	Writers   []string        `json:"writers"`
	Countries []string        `json:"countries"`
	Languages []string        `json:"languages"`
	Released  *string         `json:"released"`
	Rated     *string         `json:"rated"`
	Type      string          `json:"type"`
	IMDB      MovieDetailIMDB `json:"imdb"`
}

// PublicReview matches the canonical PublicReview view (never exposes user_email).
type PublicReview struct {
	ID           string  `json:"id"`
	MovieID      string  `json:"movie_id"`
	UserID       string  `json:"user_id"`
	UserName     string  `json:"user_name"`
	Rating       *int    `json:"rating"`
	RatingSource *string `json:"rating_source"`
	Comment      *string `json:"comment"`
	Date         *string `json:"date"`
}

// ExportMovieIMDB is the embedded imdb subdocument for NDJSON movie export.
type ExportMovieIMDB struct {
	Rating *float64 `json:"rating"`
	Votes  *int     `json:"votes"`
}

// ExportMovie matches /v1/export/movies lines (05-apis.md §2.1).
type ExportMovie struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	Year      *int            `json:"year"`
	Genres    []string        `json:"genres"`
	Directors []string        `json:"directors"`
	Cast      []string        `json:"cast"`
	Writers   []string        `json:"writers"`
	Countries []string        `json:"countries"`
	Languages []string        `json:"languages"`
	Plot      string          `json:"plot"`
	IMDB      ExportMovieIMDB `json:"imdb"`
	Type      string          `json:"type"`
}

// ExportRating matches /v1/export/ratings lines (05-apis.md §2.1).
type ExportRating struct {
	UserID  string  `json:"user_id"`
	MovieID string  `json:"movie_id"`
	Rating  *int    `json:"rating"`
	Date    *string `json:"date"`
}
