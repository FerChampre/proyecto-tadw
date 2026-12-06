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

// All returns a fresh copy of the 25 closed genres from 01-modelo-canonico.md §3.1.1.
func All() []string {
	out := make([]string, len(closedCatalog))
	copy(out, closedCatalog)
	return out
}

// IsValid reports whether genre belongs to the closed 25-genre catalog.
func IsValid(genre string) bool {
	_, ok := closedSet[genre]
	return ok
}
