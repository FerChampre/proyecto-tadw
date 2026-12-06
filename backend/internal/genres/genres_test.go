package genres

import "testing"

func TestClosedGenreCatalog(t *testing.T) {
	all := All()
	if len(all) != 25 {
		t.Fatalf("expected 25 closed genres, got %d", len(all))
	}

	for _, genre := range all {
		if !IsValid(genre) {
			t.Fatalf("expected %q to be valid", genre)
		}
	}

	// Mutating returned slice must not affect subsequent calls.
	all[0] = "Mutated"
	if All()[0] != "Action" {
		t.Fatalf("expected All() to return defensive copy")
	}

	invalidCases := []string{"", "action", "Sci-fi", "Cyberpunk", " Drama "}
	for _, invalid := range invalidCases {
		if IsValid(invalid) {
			t.Fatalf("expected %q to be invalid", invalid)
		}
	}
}
