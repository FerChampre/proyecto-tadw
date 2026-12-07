package genres

var closedCatalog = []string{
	"Action",
	"Adventure",
	"Animation",
	"Biography",
	"Comedy",
	"Crime",
	"Documentary",
	"Drama",
	"Family",
	"Fantasy",
	"Film-Noir",
	"History",
	"Horror",
	"Music",
	"Musical",
	"Mystery",
	"News",
	"Romance",
	"Sci-Fi",
	"Short",
	"Sport",
	"Talk-Show",
	"Thriller",
	"War",
	"Western",
}

var closedSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(closedCatalog))
	for _, genre := range closedCatalog {
		set[genre] = struct{}{}
	}
	return set
}()

// LocalizedGenre represents a genre filter value together with its display label.
type LocalizedGenre struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

var spanishLabels = map[string]string{
	"Action":      "Acción",
	"Adventure":   "Aventura",
	"Animation":   "Animación",
	"Biography":   "Biografía",
	"Comedy":      "Comedia",
	"Crime":       "Crimen",
	"Documentary": "Documental",
	"Drama":       "Drama",
	"Family":      "Familiar",
	"Fantasy":     "Fantasía",
	"Film-Noir":   "Cine negro",
	"History":     "Historia",
	"Horror":      "Terror",
	"Music":       "Música",
	"Musical":     "Musical",
	"Mystery":     "Misterio",
	"News":        "Noticias",
	"Romance":     "Romance",
	"Sci-Fi":      "Ciencia ficción",
	"Short":       "Cortometraje",
	"Sport":       "Deportes",
	"Talk-Show":   "Programa de entrevistas",
	"Thriller":    "Suspenso",
	"War":         "Bélica",
	"Western":     "Wéstern",
}

// All returns a fresh copy of the 25 closed genres from 01-modelo-canonico.md §3.1.1.
func All() []string {
	out := make([]string, len(closedCatalog))
	copy(out, closedCatalog)
	return out
}

// AllLocalized returns all 25 closed genres in canonical order with localized labels.
// When lang is "es", fixed Spanish labels are returned; otherwise label equals value.
func AllLocalized(lang string) []LocalizedGenre {
	out := make([]LocalizedGenre, len(closedCatalog))
	for i, value := range closedCatalog {
		label := value
		if lang == "es" {
			if localized, ok := spanishLabels[value]; ok {
				label = localized
			}
		}
		out[i] = LocalizedGenre{Value: value, Label: label}
	}
	return out
}

// IsValid reports whether genre belongs to the closed 25-genre catalog.
func IsValid(genre string) bool {
	_, ok := closedSet[genre]
	return ok
}
