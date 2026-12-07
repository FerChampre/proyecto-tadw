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

	esGenres := AllLocalized("es")
	if len(esGenres) != 25 || esGenres[0] != (LocalizedGenre{Value: "Action", Label: "Acción"}) {
		t.Fatalf("unexpected first localized es genre: %+v", esGenres[0])
	}
	var foundSciFi bool
	for _, item := range esGenres {
		if item.Label == "" {
			t.Fatalf("empty Spanish label for %+v", item)
		}
		if item.Value == "Sci-Fi" {
			foundSciFi = true
			if item.Label != "Ciencia ficción" {
				t.Fatalf("unexpected Sci-Fi es label: %+v", item)
			}
		}
	}
	if !foundSciFi {
		t.Fatal("Sci-Fi missing from AllLocalized(es)")
	}

	for _, fallbackLang := range []string{"en", "", "jp"} {
		items := AllLocalized(fallbackLang)
		if len(items) != 25 {
			t.Fatalf("expected 25 genres for %q, got %d", fallbackLang, len(items))
		}
		for i, item := range items {
			if item.Value != closedCatalog[i] || item.Label != item.Value {
				t.Fatalf("lang=%q idx=%d got %+v, want %q", fallbackLang, i, item, closedCatalog[i])
			}
		}
	}
}
