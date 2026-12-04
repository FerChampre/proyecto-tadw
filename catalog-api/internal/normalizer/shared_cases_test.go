package normalizer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type sharedTestFixture struct {
	SchemaVersion int      `json:"schema_version"`
	ReferenceYear int      `json:"reference_year"`
	ClosedGenres  []string `json:"closed_genres"`
	Suites        struct {
		Title []struct {
			Name     string  `json:"name"`
			Input    any     `json:"input"`
			Expected *string `json:"expected"`
		} `json:"title"`
		Year []struct {
			Name     string  `json:"name"`
			Input    any     `json:"input"`
			Released *string `json:"released"`
			Expected *int    `json:"expected"`
		} `json:"year"`
		Runtime []struct {
			Name     string `json:"name"`
			Input    any    `json:"input"`
			Expected *int   `json:"expected"`
		} `json:"runtime"`
		Genres []struct {
			Name     string   `json:"name"`
			Input    any      `json:"input"`
			Expected []string `json:"expected"`
		} `json:"genres"`
		IMDBRating []struct {
			Name     string   `json:"name"`
			Input    any      `json:"input"`
			Expected *float64 `json:"expected"`
		} `json:"imdb_rating"`
		IMDBVotes []struct {
			Name     string `json:"name"`
			Input    any    `json:"input"`
			Expected *int   `json:"expected"`
		} `json:"imdb_votes"`
		ReviewRating []struct {
			Name     string `json:"name"`
			Input    any    `json:"input"`
			Expected *int   `json:"expected"`
		} `json:"review_rating"`
		ReviewDate []struct {
			Name     string  `json:"name"`
			Input    any     `json:"input"`
			Expected *string `json:"expected"`
		} `json:"review_date"`
	} `json:"suites"`
}

func loadSharedFixture(t *testing.T) sharedTestFixture {
	t.Helper()

	path := os.Getenv("NORMALIZATION_TEST_CASES")
	if path == "" {
		path = filepath.Join("..", "..", "..", "docs", "contratos", "normalization-test-cases.json")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to load shared normalization test cases at %q: %v", path, err)
	}

	var fixture sharedTestFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("failed to parse shared normalization test cases: %v", err)
	}
	return fixture
}

func TestSharedNormalizationCases(t *testing.T) {
	fixture := loadSharedFixture(t)

	if !reflect.DeepEqual(ClosedGenres, fixture.ClosedGenres) {
		t.Fatalf("ClosedGenres mismatch:\ngot:  %v\nwant: %v", ClosedGenres, fixture.ClosedGenres)
	}

	for _, testCase := range fixture.Suites.Title {
		t.Run("title/"+testCase.Name, func(t *testing.T) {
			actual := NormalizeTitle(testCase.Input)
			if !equalPtr(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", fmtPtr(actual), fmtPtr(testCase.Expected))
			}
		})
	}

	for _, testCase := range fixture.Suites.Year {
		t.Run("year/"+testCase.Name, func(t *testing.T) {
			var released any
			if testCase.Released != nil {
				parsed, err := time.Parse(time.RFC3339, *testCase.Released)
				if err != nil {
					t.Fatalf("invalid released timestamp in fixture: %v", err)
				}
				released = parsed
			}
			actual := NormalizeYear(testCase.Input, released, fixture.ReferenceYear)
			if !equalPtr(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", fmtPtr(actual), fmtPtr(testCase.Expected))
			}
		})
	}

	for _, testCase := range fixture.Suites.Runtime {
		t.Run("runtime/"+testCase.Name, func(t *testing.T) {
			actual := NormalizeRuntime(testCase.Input)
			if !equalPtr(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", fmtPtr(actual), fmtPtr(testCase.Expected))
			}
		})
	}

	for _, testCase := range fixture.Suites.Genres {
		t.Run("genres/"+testCase.Name, func(t *testing.T) {
			actual := NormalizeGenres(testCase.Input)
			if actual == nil {
				t.Fatalf("genres slice must never be nil")
			}
			if !reflect.DeepEqual(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", actual, testCase.Expected)
			}
		})
	}

	for _, testCase := range fixture.Suites.IMDBRating {
		t.Run("imdb_rating/"+testCase.Name, func(t *testing.T) {
			actual := NormalizeIMDBRating(testCase.Input)
			if !equalPtr(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", fmtPtr(actual), fmtPtr(testCase.Expected))
			}
		})
	}

	for _, testCase := range fixture.Suites.IMDBVotes {
		t.Run("imdb_votes/"+testCase.Name, func(t *testing.T) {
			actual := NormalizeIMDBVotes(testCase.Input)
			if !equalPtr(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", fmtPtr(actual), fmtPtr(testCase.Expected))
			}
		})
	}

	for _, testCase := range fixture.Suites.ReviewRating {
		t.Run("review_rating/"+testCase.Name, func(t *testing.T) {
			actual := NormalizeReviewRating(testCase.Input)
			if !equalPtr(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", fmtPtr(actual), fmtPtr(testCase.Expected))
			}
		})
	}

	for _, testCase := range fixture.Suites.ReviewDate {
		t.Run("review_date/"+testCase.Name, func(t *testing.T) {
			actual := formatDatePtr(NormalizeReviewDate(testCase.Input))
			if !equalPtr(actual, testCase.Expected) {
				t.Fatalf("got %v, want %v", fmtPtr(actual), fmtPtr(testCase.Expected))
			}
		})
	}
}

func equalPtr[T comparable](actual, expected *T) bool {
	if actual == nil && expected == nil {
		return true
	}
	if actual == nil || expected == nil {
		return false
	}
	return *actual == *expected
}

func fmtPtr[T any](ptr *T) any {
	if ptr == nil {
		return "<nil>"
	}
	return *ptr
}
