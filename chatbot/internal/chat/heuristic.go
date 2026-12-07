package chat

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	quotedTitleRe = regexp.MustCompile(`["“”']([^"“”']{2,60})["“”']`)
	yearRe        = regexp.MustCompile(`\b(19\d{2}|20[0-3]\d)\b`)
	decadeRe      = regexp.MustCompile(`(?i)\b(?:(?:los|años|anos)\s+(20|[3-9]0)'?s?|(?:the\s+)?(19[2-9]0|20[0-2]0)s|(?:the\s+)?(20|[3-9]0)'?s)\b`)
	personCueRe   = regexp.MustCompile(`(?i)\b(?:pel[ií]culas?|films?|movies?|dirigid[ao]s?\s+por|directed\s+by|hechas\s+por)\s+(?:de|por|con|by|with|starring|from)\s+`)
	wordRe        = regexp.MustCompile(`[a-záéíóúñü0-9-]+`)
)

var genreKeywords = []struct {
	keyword string
	genre   string
}{
	{"ciencia ficción", "Sci-Fi"},
	{"ciencia ficcion", "Sci-Fi"},
	{"sci-fi", "Sci-Fi"},
	{"scifi", "Sci-Fi"},
	{"science fiction", "Sci-Fi"},
	{"terror", "Horror"},
	{"horror", "Horror"},
	{"miedo", "Horror"},
	{"comedia", "Comedy"},
	{"comedy", "Comedy"},
	{"accion", "Action"},
	{"acción", "Action"},
	{"action", "Action"},
	{"aventura", "Adventure"},
	{"adventure", "Adventure"},
	{"animacion", "Animation"},
	{"animación", "Animation"},
	{"animada", "Animation"},
	{"animation", "Animation"},
	{"biografia", "Biography"},
	{"biografía", "Biography"},
	{"biography", "Biography"},
	{"crimen", "Crime"},
	{"crime", "Crime"},
	{"policial", "Crime"},
	{"documental", "Documentary"},
	{"documentary", "Documentary"},
	{"drama", "Drama"},
	{"familia", "Family"},
	{"familiar", "Family"},
	{"family", "Family"},
	{"fantasia", "Fantasy"},
	{"fantasía", "Fantasy"},
	{"fantasy", "Fantasy"},
	{"film-noir", "Film-Noir"},
	{"historia", "History"},
	{"histórica", "History"},
	{"history", "History"},
	{"musica", "Music"},
	{"música", "Music"},
	{"music", "Music"},
	{"musical", "Musical"},
	{"misterio", "Mystery"},
	{"mystery", "Mystery"},
	{"romance", "Romance"},
	{"romantica", "Romance"},
	{"romántica", "Romance"},
	{"amor", "Romance"},
	{"suspenso", "Thriller"},
	{"thriller", "Thriller"},
	{"guerra", "War"},
	{"bélica", "War"},
	{"war", "War"},
	{"western", "Western"},
	{"vaqueros", "Western"},
	{"deporte", "Sport"},
	{"deportes", "Sport"},
	{"sport", "Sport"},
}

var canonicalGenres = map[string]string{
	"action":      "Action",
	"adventure":   "Adventure",
	"animation":   "Animation",
	"biography":   "Biography",
	"comedy":      "Comedy",
	"crime":       "Crime",
	"documentary": "Documentary",
	"drama":       "Drama",
	"family":      "Family",
	"fantasy":     "Fantasy",
	"film-noir":   "Film-Noir",
	"history":     "History",
	"horror":      "Horror",
	"music":       "Music",
	"musical":     "Musical",
	"mystery":     "Mystery",
	"news":        "News",
	"reality-tv":  "Reality-TV",
	"romance":     "Romance",
	"sci-fi":      "Sci-Fi",
	"short":       "Short",
	"sport":       "Sport",
	"talk-show":   "Talk-Show",
	"thriller":    "Thriller",
	"war":         "War",
	"western":     "Western",
}

var offTopicIndicators = []string{
	"slice en go",
	"golang",
	"python",
	"javascript",
	"typescript",
	"sql query",
	"base de datos",
	"receta de",
	"recipe for",
	"pronóstico del tiempo",
	"weather forecast",
	"bitcoin",
	"criptomoneda",
	"ecuación",
	"derivada",
	"integral",
}

var movieIndicators = []string{
	"película", "pelicula", "películas", "peliculas", "peli", "film", "films",
	"movie", "movies", "cinema", "cine", "director", "actor", "actriz",
	"trama", "sinopsis", "plot", "imdb", "recomienda", "recomiéndame",
	"recommend", "parecida", "similar", "catálogo", "catalogo",
}

var esToEnSearchHints = map[string]string{
	"espacio":      "space",
	"espacial":     "space",
	"sueños":       "dream",
	"sueño":        "dream",
	"tiempo":       "time",
	"viaje":        "travel",
	"giro":         "twist",
	"inesperado":   "twist surprise",
	"fantasmas":    "ghost haunted",
	"fantasma":     "ghost haunted",
	"asesino":      "killer murder",
	"detective":    "detective",
	"futuro":       "future",
	"robots":       "robot",
	"alienigenas":  "alien",
	"extraterrestre": "alien",
	"guerra":       "war",
	"amor":         "love",
	"familia":      "family",
}

var queryStopwords = map[string]struct{}{
	"de": {}, "la": {}, "el": {}, "los": {}, "las": {}, "un": {}, "una": {}, "unos": {}, "unas": {},
	"con": {}, "sin": {}, "para": {}, "por": {}, "en": {}, "y": {}, "o": {}, "que": {}, "del": {},
	"me": {}, "mi": {}, "tu": {}, "su": {}, "algo": {}, "sobre": {}, "entre": {}, "tienen": {},
	"tiene": {}, "tenes": {}, "tenés": {}, "hay": {}, "existe": {}, "existen": {}, "alguna": {},
	"algun": {}, "algún": {}, "catalogo": {}, "catálogo": {}, "catalog": {}, "podes": {}, "podés": {},
	"decime": {}, "dime": {}, "busco": {}, "comun": {}, "común": {}, "the": {}, "a": {}, "an": {},
	"and": {}, "or": {}, "of": {}, "in": {}, "with": {}, "to": {}, "for": {}, "from": {}, "about": {},
	"is": {}, "are": {}, "there": {}, "any": {}, "have": {}, "does": {}, "recommend": {}, "recomienda": {},
	"recomiendame": {}, "recomiéndame": {}, "dame": {}, "busca": {}, "buscar": {}, "quiero": {},
	"ver": {}, "pelicula": {}, "película": {}, "peliculas": {}, "películas": {}, "movie": {}, "movies": {},
	"parecida": {}, "similar": {}, "anos": {}, "años": {},
}

var openingNonTitleWords = map[string]struct{}{
	"qué": {}, "que": {}, "cuál": {}, "cual": {}, "cuáles": {}, "cuales": {}, "quién": {}, "quien": {},
	"cómo": {}, "como": {}, "dónde": {}, "donde": {}, "hay": {}, "existe": {}, "existen": {},
	"tenés": {}, "tenes": {}, "tienen": {}, "tiene": {}, "podés": {}, "podes": {}, "puedo": {},
	"quiero": {}, "busco": {}, "buscar": {}, "dame": {}, "decime": {}, "dime": {}, "hola": {}, "buenas": {},
	"alguna": {}, "algun": {}, "algún": {}, "recomiéndame": {}, "recomiendame": {}, "recomendame": {},
	"recomienda": {}, "sugerime": {}, "recommend": {}, "suggest": {}, "tell": {}, "what": {}, "which": {},
	"who": {}, "where": {}, "how": {}, "is": {}, "are": {}, "do": {}, "does": {}, "can": {}, "could": {},
	"show": {}, "find": {}, "any": {}, "give": {}, "list": {}, "compare": {}, "hi": {}, "hello": {}, "hey": {},
}

// NormalizeGenre normaliza un género contra el catálogo cerrado; devuelve "" si no coincide.
func NormalizeGenre(raw string) string {
	return canonicalGenres[strings.ToLower(strings.TrimSpace(raw))]
}

// IsFilteredTopicQuery indica si la consulta busca películas por persona, tema o saga ("películas de X")
// en lugar de nombrar un título específico entre comillas o comparar títulos.
func IsFilteredTopicQuery(message string) bool {
	if len(quotedTitleRe.FindAllString(message, 1)) > 0 {
		return false
	}
	return personCueRe.MatchString(message)
}

// ExtractHeuristic deriva una intención y filtros deterministas cuando el Paso 1 falla.
func ExtractHeuristic(message string, hasUserID bool) IntentExtraction {
	lower := strings.ToLower(strings.TrimSpace(message))
	res := IntentExtraction{
		Intent: "search",
		Titles: extractCandidateTitles(message),
	}
	if IsFilteredTopicQuery(message) {
		res.Titles = nil
	}

	if isLikelyOffTopic(lower) {
		res.Intent = "off_topic"
		return res
	}

	for _, gk := range genreKeywords {
		if strings.Contains(lower, gk.keyword) {
			res.Genre = gk.genre
			break
		}
	}

	if yf, yt := extractYearRange(lower); yf > 0 || yt > 0 {
		res.YearFrom = yf
		res.YearTo = yt
	}

	if strings.Contains(lower, "similar") || strings.Contains(lower, "parecida") || strings.Contains(lower, "como ") && len(res.Titles) > 0 {
		res.Intent = "similar"
	} else if len(res.Titles) >= 2 || strings.Contains(lower, "común") || strings.Contains(lower, "common") || strings.Contains(lower, "compar") {
		res.Intent = "compare"
	} else if len(res.Titles) == 1 && (strings.Contains(lower, "trata") || strings.Contains(lower, "about") || strings.Contains(lower, "director") || strings.Contains(lower, "reparto") || strings.Contains(lower, "cast")) {
		res.Intent = "details"
	}

	if hasUserID && (strings.Contains(lower, "para mí") || strings.Contains(lower, "para mi") || strings.Contains(lower, "for me") ||
		strings.Contains(lower, "mi gusto") || strings.Contains(lower, "my taste") || strings.Contains(lower, "recomiéndame") ||
		strings.Contains(lower, "recomiendame") || strings.Contains(lower, "recommend")) {
		res.UseUserRecs = true
		if len(res.Titles) == 0 && res.Genre == "" {
			res.Intent = "recommend"
		}
	}

	res.SearchQueryEN = buildHeuristicSearchQuery(lower)
	if res.SearchQueryEN == "" && res.Genre != "" {
		res.SearchQueryEN = strings.ToLower(res.Genre)
	}
	return res
}

func isLikelyOffTopic(lower string) bool {
	hasMovieCue := false
	for _, m := range movieIndicators {
		if strings.Contains(lower, m) {
			hasMovieCue = true
			break
		}
	}
	if hasMovieCue {
		return false
	}
	for _, off := range offTopicIndicators {
		if strings.Contains(lower, off) {
			return true
		}
	}
	return false
}

func extractYearRange(lower string) (int, int) {
	if m := decadeRe.FindStringSubmatch(lower); len(m) >= 4 {
		raw := m[1]
		if raw == "" {
			raw = m[2]
		}
		if raw == "" {
			raw = m[3]
		}
		if d, err := strconv.Atoi(raw); err == nil {
			var base int
			if d >= 1900 {
				base = d
			} else if d == 20 {
				base = 2020
			} else {
				base = 1900 + d
			}
			return base, base + 9
		}
	}
	matches := yearRe.FindAllString(lower, 2)
	if len(matches) == 2 {
		y1, _ := strconv.Atoi(matches[0])
		y2, _ := strconv.Atoi(matches[1])
		if y1 > y2 {
			y1, y2 = y2, y1
		}
		return y1, y2
	}
	if len(matches) == 1 {
		y, _ := strconv.Atoi(matches[0])
		if strings.Contains(lower, "desde") || strings.Contains(lower, "after") || strings.Contains(lower, "since") {
			return y, 0
		}
		if strings.Contains(lower, "antes") || strings.Contains(lower, "before") {
			return 0, y
		}
		return y, y
	}
	return 0, 0
}

func extractCandidateTitles(message string) []string {
	var titles []string
	seen := make(map[string]struct{})
	add := func(s string) {
		clean := strings.TrimSpace(strings.Trim(s, "?!.,:;"))
		if clean == "" {
			return
		}
		key := strings.ToLower(clean)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		titles = append(titles, clean)
	}

	for _, m := range quotedTitleRe.FindAllStringSubmatch(message, 4) {
		add(m[1])
	}

	// Detecta sustantivos propios capitalizados dentro de la oración (excluyendo palabra inicial común).
	fields := strings.Fields(message)
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			add(strings.Join(cur, " "))
			cur = nil
		}
	}
	for i, raw := range fields {
		clean := strings.Trim(raw, "¿?¡!.,:;()[]\"'")
		if clean == "" {
			flush()
			continue
		}
		first := []rune(clean)[0]
		isUpper := first >= 'A' && first <= 'Z'
		if i == 0 && len(fields) > 1 {
			if _, skip := openingNonTitleWords[strings.ToLower(clean)]; skip {
				continue
			}
		}
		if isUpper && !strings.EqualFold(clean, "DCIC-Flix26") {
			cur = append(cur, clean)
		} else {
			flush()
		}
	}
	flush()
	if len(titles) > 3 {
		return titles[:3]
	}
	return titles
}

func buildHeuristicSearchQuery(lower string) string {
	tokens := wordRe.FindAllString(lower, -1)
	var out []string
	seen := make(map[string]struct{})
	for _, tok := range tokens {
		if _, stop := queryStopwords[tok]; stop {
			continue
		}
		if yearRe.MatchString(tok) {
			continue
		}
		mapped := tok
		if hint, ok := esToEnSearchHints[tok]; ok {
			mapped = hint
		}
		for _, w := range strings.Fields(mapped) {
			if _, ok := seen[w]; ok {
				continue
			}
			seen[w] = struct{}{}
			out = append(out, w)
			if len(out) >= 8 {
				return strings.Join(out, " ")
			}
		}
	}
	return strings.Join(out, " ")
}
