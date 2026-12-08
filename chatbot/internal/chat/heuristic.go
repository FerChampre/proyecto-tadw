package chat

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	quotedTitleRe = regexp.MustCompile(`["“”«»']([^"“”«»']{2,60})["“”«»']`)
	yearRe        = regexp.MustCompile(`\b(19\d{2}|20[0-3]\d)\b`)
	decadeRe      = regexp.MustCompile(`(?i)\b(?:(?:de\s+)?(?:los\s+|las\s+)?(?:a[nñ]os\s+)?(19[2-9]0|20[0-2]0)s?|(?:los|a[nñ]os|anos)\s+(20|[3-9]0)'?s?|(?:the\s+)?(20|[3-9]0)'?s)\b`)
	topicCueRe    = regexp.MustCompile(`(?i)\b(?:pel[ií]culas?|films?|movies?|algo|qu[eé]\s+(?:ten[eé]s|tienes|hay)|dirigid[ao]s?\s+por|protagonizad[ao]s?\s+por|directed\s+by|hech[ao]s?\s+por)\s+(?:de|por|con|by|with|starring|from)\s+(.+)`)
	personCapRe   = regexp.MustCompile(`(?i:\b(?:con|por|donde\s+act[uú][ae]|donde\s+sal(?:e|ga)|donde\s+aparec[ea]|protagonizad[ao]s?\s+por|dirigid[ao]s?\s+por|hech[ao]s?\s+por|directed\s+by|starring|featuring|with|by|(?:pel[ií]culas?|films?|movies?|algo|ten[eé]s|tienes)\s+de)\s+)([A-ZÁÉÍÓÚÑ][A-Za-zÁÉÍÓÚÑáéíóúñ'-]+(?:\s+(?:(?:de|del|la|da|di|van|von|Mc|Mac)\s+)?[A-ZÁÉÍÓÚÑ][A-Za-zÁÉÍÓÚÑáéíóúñ'-]+){0,3})`)
	personLowRe   = regexp.MustCompile(`(?i)\b(?:con|donde\s+act[uú][ae]|donde\s+sal(?:e|ga)|donde\s+aparec[ea]|protagonizad[ao]s?\s+por|dirigid[ao]s?\s+por|directed\s+by|starring|featuring|pel[ií]culas?\s+de|ten[eé]s\s+de|tienes\s+de)\s+([a-záéíóúñ'-]+(?:\s+[a-záéíóúñ'-]+)?)`)
	wordRe        = regexp.MustCompile(`[a-záéíóúñü0-9-]+`)
)

var genreKeywords = []struct {
	keyword string
	genre   string
}{
	{"ciencia ficción", "Sci-Fi"},
	{"ciencia ficcion", "Sci-Fi"},
	{"science fiction", "Sci-Fi"},
	{"sci-fi", "Sci-Fi"},
	{"scifi", "Sci-Fi"},
	{"terror", "Horror"},
	{"horror", "Horror"},
	{"miedo", "Horror"},
	{"comedia", "Comedy"},
	{"comedy", "Comedy"},
	{"accion", "Action"},
	{"acción", "Action"},
	{"action", "Action"},
	{"aventura", "Adventure"},
	{"aventuras", "Adventure"},
	{"adventure", "Adventure"},
	{"animacion", "Animation"},
	{"animación", "Animation"},
	{"animada", "Animation"},
	{"animadas", "Animation"},
	{"animation", "Animation"},
	{"biografia", "Biography"},
	{"biografía", "Biography"},
	{"biografica", "Biography"},
	{"biográfica", "Biography"},
	{"biography", "Biography"},
	{"crimen", "Crime"},
	{"crime", "Crime"},
	{"policial", "Crime"},
	{"documental", "Documentary"},
	{"documentales", "Documentary"},
	{"documentary", "Documentary"},
	{"drama", "Drama"},
	{"dramatica", "Drama"},
	{"dramática", "Drama"},
	{"familia", "Family"},
	{"familiar", "Family"},
	{"family", "Family"},
	{"fantasia", "Fantasy"},
	{"fantasía", "Fantasy"},
	{"fantasy", "Fantasy"},
	{"film-noir", "Film-Noir"},
	{"cine negro", "Film-Noir"},
	{"historia", "History"},
	{"histórica", "History"},
	{"historica", "History"},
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
	{"romanticas", "Romance"},
	{"románticas", "Romance"},
	{"amor", "Romance"},
	{"suspenso", "Thriller"},
	{"thriller", "Thriller"},
	{"guerra", "War"},
	{"bélica", "War"},
	{"belica", "War"},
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
	"película", "pelicula", "películas", "peliculas", "peli", "pelis", "film", "films",
	"serie", "series", "miniserie", "miniseries",
	"movie", "movies", "cinema", "cine", "director", "directora", "actor", "actriz",
	"trama", "sinopsis", "plot", "imdb", "recomienda", "recomiéndame", "recomendame", "recomendás", "recomendas",
	"recommend", "parecido", "parecidos", "parecida", "parecidas", "similar", "catálogo", "catalogo", "actue", "actúe", "protagoniza",
}

var esToEnSearchHints = map[string]string{
	"espacio":        "space",
	"espacial":       "space",
	"sueños":         "dream",
	"sueño":          "dream",
	"tiempo":         "time",
	"viaje":          "travel",
	"viajes":         "travel",
	"giro":           "twist",
	"inesperado":     "twist surprise",
	"sorpresa":       "surprise",
	"fantasmas":      "ghost haunted",
	"fantasma":       "ghost haunted",
	"zombies":        "zombie",
	"vampiros":       "vampire",
	"asesino":        "killer murder",
	"detective":      "detective",
	"mafia":          "mafia mob",
	"robo":           "heist robbery",
	"atraco":         "heist robbery",
	"venganza":       "revenge",
	"futuro":         "future",
	"distopia":       "dystopia",
	"distopía":       "dystopia",
	"robots":         "robot",
	"robot":          "robot",
	"alienigenas":    "alien",
	"alienígenas":    "alien",
	"extraterrestre": "alien",
	"extraterrestres": "alien",
	"aliens":         "alien",
	"nave":           "spaceship",
	"guerra":         "war",
	"amor":           "love",
	"familia":        "family",
	"boxeo":          "boxing",
	"navidad":        "christmas",
	"inteligencia":   "artificial intelligence",
	"paradoja":       "paradox",
	"multiverso":     "multiverse",
	"oscura":         "dark",
	"oscuro":         "dark",
	"divertida":      "funny comedy",
	"graciosa":       "funny comedy",
	"psicologico":    "psychological",
	"psicológico":    "psychological",
}

var spanishDecadeWords = map[string]int{
	"cincuenta": 1950,
	"sesenta":   1960,
	"setenta":   1970,
	"ochenta":   1980,
	"noventa":   1990,
}

var queryStopwords = map[string]struct{}{
	"de": {}, "la": {}, "el": {}, "los": {}, "las": {}, "un": {}, "una": {}, "unos": {}, "unas": {},
	"con": {}, "sin": {}, "para": {}, "por": {}, "en": {}, "y": {}, "o": {}, "e": {}, "que": {}, "del": {}, "al": {},
	"me": {}, "te": {}, "se": {}, "le": {}, "les": {}, "nos": {}, "mi": {}, "mis": {}, "tu": {}, "su": {}, "sus": {},
	"algo": {}, "alguno": {}, "sobre": {}, "acerca": {}, "entre": {}, "tienen": {}, "tiene": {}, "tenes": {}, "tenés": {},
	"tienes": {}, "hay": {}, "existe": {}, "existen": {}, "alguna": {}, "algun": {}, "algún": {}, "algunas": {},
	"catalogo": {}, "catálogo": {}, "catalog": {}, "podes": {}, "podés": {}, "puedo": {}, "puede": {},
	"decime": {}, "dime": {}, "busco": {}, "buscar": {}, "busca": {}, "comun": {}, "común": {},
	"recomienda": {}, "recomiendame": {}, "recomiéndame": {}, "recomendame": {}, "recomendas": {}, "recomendás": {},
	"sugerime": {}, "sugiere": {}, "dame": {}, "quiero": {}, "ver": {}, "hoy": {}, "noche": {},
	"peli": {}, "pelis": {}, "pelicula": {}, "película": {}, "peliculas": {}, "películas": {},
	"serie": {}, "series": {}, "miniserie": {}, "miniseries": {}, "show": {}, "shows": {}, "genial": {}, "gracias": {},
	"buena": {}, "bueno": {}, "buenas": {}, "buenos": {}, "mejor": {}, "mejores": {}, "excelente": {},
	"parecido": {}, "parecidos": {}, "parecida": {}, "parecidas": {}, "similar": {}, "similares": {}, "comparar": {}, "diferencia": {}, "diferencias": {},
	"actue": {}, "actúe": {}, "actua": {}, "actúa": {}, "sale": {}, "salga": {}, "aparece": {}, "trabaja": {},
	"dirigio": {}, "dirigió": {}, "dirigida": {}, "dirigidas": {}, "protagonizada": {}, "protagonizadas": {},
	"hecha": {}, "hechas": {}, "donde": {}, "dónde": {}, "como": {}, "cómo": {}, "cual": {}, "cuál": {},
	"cuales": {}, "cuáles": {}, "quien": {}, "quién": {}, "esta": {}, "este": {}, "esa": {}, "ese": {},
	"eso": {}, "esas": {}, "esos": {}, "mas": {}, "más": {}, "muy": {}, "bien": {}, "tipo": {}, "estilo": {}, "onda": {},
	"trata": {}, "trate": {}, "tenga": {}, "tengan": {}, "anos": {}, "años": {},
	"the": {}, "a": {}, "an": {}, "and": {}, "or": {}, "of": {}, "in": {}, "with": {}, "to": {}, "for": {}, "from": {},
	"about": {}, "is": {}, "are": {}, "there": {}, "any": {}, "have": {}, "does": {}, "recommend": {}, "suggest": {},
	"movie": {}, "movies": {}, "film": {}, "films": {}, "watch": {}, "good": {}, "best": {}, "some": {}, "something": {},
	"directed": {}, "starring": {}, "acting": {}, "actor": {}, "actress": {}, "director": {}, "featuring": {},
}

var openingNonTitleWords = map[string]struct{}{
	"qué": {}, "que": {}, "cuál": {}, "cual": {}, "cuáles": {}, "cuales": {}, "quién": {}, "quien": {},
	"cómo": {}, "como": {}, "dónde": {}, "donde": {}, "hay": {}, "existe": {}, "existen": {},
	"tenés": {}, "tenes": {}, "tienes": {}, "tienen": {}, "tiene": {}, "podés": {}, "podes": {}, "puedo": {},
	"quiero": {}, "busco": {}, "buscar": {}, "dame": {}, "decime": {}, "dime": {}, "hola": {}, "buenas": {},
	"alguna": {}, "algun": {}, "algún": {}, "algo": {}, "recomiéndame": {}, "recomiendame": {}, "recomendame": {},
	"recomienda": {}, "sugerime": {}, "recommend": {}, "suggest": {}, "tell": {}, "what": {}, "which": {},
	"who": {}, "where": {}, "how": {}, "is": {}, "are": {}, "do": {}, "does": {}, "can": {}, "could": {},
	"show": {}, "find": {}, "any": {}, "give": {}, "list": {}, "compare": {}, "hi": {}, "hello": {}, "hey": {},
	"si": {}, "sí": {}, "y": {}, "e": {}, "o": {},
}

// NormalizeGenre normaliza un género contra el catálogo cerrado; devuelve "" si no coincide.
func NormalizeGenre(raw string) string {
	return canonicalGenres[strings.ToLower(strings.TrimSpace(raw))]
}

func containsWholePhrase(lower, phrase string) bool {
	if phrase == "" {
		return false
	}
	start := 0
	for {
		idx := strings.Index(lower[start:], phrase)
		if idx < 0 {
			return false
		}
		absStart := start + idx
		absEnd := absStart + len(phrase)
		leftOK := absStart == 0 || !isWordRune(lastRune(lower[:absStart]))
		rightOK := absEnd == len(lower) || !isWordRune(firstRune(lower[absEnd:]))
		if leftOK && rightOK {
			return true
		}
		start = absStart + 1
	}
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) rune {
	var last rune
	for _, r := range s {
		last = r
	}
	return last
}

func extractGenre(lower string) (genre string, matchedKW string) {
	for _, gk := range genreKeywords {
		if containsWholePhrase(lower, gk.keyword) {
			return gk.genre, gk.keyword
		}
	}
	return "", ""
}

func isGenreOrTimeTail(tail string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(tail))
	if trimmed == "" {
		return true
	}
	for _, gk := range genreKeywords {
		if strings.HasPrefix(trimmed, gk.keyword) {
			rest := trimmed[len(gk.keyword):]
			if rest == "" || !isWordRune(firstRune(rest)) {
				return true
			}
		}
	}
	if loc := decadeRe.FindStringIndex(trimmed); loc != nil && loc[0] == 0 {
		return true
	}
	if loc := yearRe.FindStringIndex(trimmed); loc != nil && loc[0] == 0 {
		return true
	}
	// Descartar construcciones con artículo indefinido/definido seguidas de tema ("con un giro inesperado", "de los 90").
	fields := strings.Fields(trimmed)
	if len(fields) > 0 {
		switch fields[0] {
		case "un", "una", "unos", "unas", "los", "las", "el", "la", "a", "an", "the":
			return true
		}
	}
	return false
}

// IsFilteredTopicQuery indica si la consulta busca películas por persona, tema o saga ("películas de X")
// en lugar de nombrar un título específico entre comillas o comparar títulos.
func IsFilteredTopicQuery(message string) bool {
	if quotedTitleRe.MatchString(message) {
		return false
	}
	if len(extractPeople(message)) > 0 {
		return true
	}
	m := topicCueRe.FindStringSubmatch(message)
	if len(m) < 2 {
		return false
	}
	return !isGenreOrTimeTail(m[1])
}

func extractPeople(message string) []string {
	var people []string
	seen := make(map[string]struct{})
	add := func(cand string) {
		clean := strings.TrimSpace(strings.Trim(cand, "¿?¡!.,:;()[]\"'"))
		if clean == "" || strings.EqualFold(clean, "Star Wars") || strings.EqualFold(clean, "DCIC-Flix26") {
			return
		}
		lowerCand := strings.ToLower(clean)
		if g, _ := extractGenre(lowerCand); g != "" {
			return
		}
		if _, stop := queryStopwords[lowerCand]; stop {
			return
		}
		if _, dup := seen[lowerCand]; dup {
			return
		}
		seen[lowerCand] = struct{}{}
		people = append(people, clean)
	}

	for _, m := range personCapRe.FindAllStringSubmatch(message, 4) {
		if len(m) >= 2 {
			add(m[1])
		}
	}
	if len(people) == 0 {
		for _, m := range personLowRe.FindAllStringSubmatch(message, 4) {
			if len(m) < 2 {
				continue
			}
			tail := strings.TrimSpace(m[1])
			if isGenreOrTimeTail(tail) {
				continue
			}
			var keep []string
			for _, tok := range strings.Fields(strings.ToLower(tail)) {
				if _, stop := queryStopwords[tok]; stop {
					break
				}
				if _, hint := esToEnSearchHints[tok]; hint {
					break
				}
				if _, dec := spanishDecadeWords[tok]; dec {
					break
				}
				if g, _ := extractGenre(tok); g != "" {
					break
				}
				if yearRe.MatchString(tok) || isShortNumber(tok) {
					break
				}
				keep = append(keep, tok)
			}
			if len(keep) > 0 {
				add(strings.Join(keep, " "))
			}
		}
	}
	if len(people) > 3 {
		return people[:3]
	}
	return people
}

// ExtractHeuristic deriva una intención y filtros deterministas cuando el Paso 1 falla o necesita refuerzo.
func ExtractHeuristic(message string, hasUserID bool) IntentExtraction {
	lower := strings.ToLower(strings.TrimSpace(message))
	res := IntentExtraction{
		Intent: "search",
		People: extractPeople(message),
		Titles: extractCandidateTitles(message),
	}
	if len(res.People) > 0 || IsFilteredTopicQuery(message) {
		res.Titles = filterTitlesAgainstPeople(res.Titles, res.People)
		if len(res.People) > 0 || IsFilteredTopicQuery(message) {
			// Si hay cue de saga/tema sin comillas ("pelicula de Star Wars"), evitamos tratarlo como título exacto.
			if !quotedTitleRe.MatchString(message) && IsFilteredTopicQuery(message) {
				res.Titles = nil
			}
		}
	}

	if isLikelyOffTopic(lower) {
		res.Intent = "off_topic"
		return res
	}

	genre, matchedGenreKW := extractGenre(lower)
	res.Genre = genre
	if matchedGenreKW != "" && !quotedTitleRe.MatchString(message) {
		res.Titles = filterTitlesAgainstPhrase(res.Titles, matchedGenreKW)
	}

	if yf, yt := extractYearRange(lower); yf > 0 || yt > 0 {
		res.YearFrom = yf
		res.YearTo = yt
	}

	if strings.Contains(lower, "similar") || strings.Contains(lower, "parecido") || strings.Contains(lower, "parecidos") ||
		strings.Contains(lower, "parecida") || strings.Contains(lower, "parecidas") || (strings.Contains(lower, "como ") && len(res.Titles) > 0) {
		res.Intent = "similar"
	} else if len(res.Titles) >= 2 || strings.Contains(lower, "común") || strings.Contains(lower, "comun") || strings.Contains(lower, "common") || strings.Contains(lower, "compar") {
		res.Intent = "compare"
	} else if len(res.Titles) == 1 && (strings.Contains(lower, "trata") || strings.Contains(lower, "about") || strings.Contains(lower, "director") || strings.Contains(lower, "reparto") || strings.Contains(lower, "cast")) {
		res.Intent = "details"
	} else if len(res.Titles) == 0 && len(res.People) == 0 && res.Genre == "" && res.YearFrom == 0 && res.YearTo == 0 &&
		(strings.Contains(lower, "recomiend") || strings.Contains(lower, "recomend") || strings.Contains(lower, "recommend") || strings.Contains(lower, "suger")) {
		res.Intent = "recommend"
	}

	if hasUserID && (strings.Contains(lower, "para mí") || strings.Contains(lower, "para mi") || strings.Contains(lower, "for me") ||
		strings.Contains(lower, "mi gusto") || strings.Contains(lower, "my taste") || strings.Contains(lower, "recomiéndame") ||
		strings.Contains(lower, "recomiendame") || strings.Contains(lower, "recomendame") || strings.Contains(lower, "recommend")) {
		res.UseUserRecs = true
		if len(res.Titles) == 0 && len(res.People) == 0 && res.Genre == "" {
			res.Intent = "recommend"
		}
	}

	res.SearchQueryEN = buildHeuristicSearchQuery(lower, matchedGenreKW)
	if res.SearchQueryEN == "" && len(res.People) > 0 {
		res.SearchQueryEN = strings.ToLower(strings.Join(res.People, " "))
	}
	return res
}

func filterTitlesAgainstPeople(titles, people []string) []string {
	if len(titles) == 0 || len(people) == 0 {
		return titles
	}
	var out []string
	for _, t := range titles {
		lt := strings.ToLower(strings.TrimSpace(t))
		overlaps := false
		for _, p := range people {
			lp := strings.ToLower(strings.TrimSpace(p))
			if lp != "" && (lt == lp || strings.Contains(lp, lt) || strings.Contains(lt, lp)) {
				overlaps = true
				break
			}
		}
		if !overlaps {
			out = append(out, t)
		}
	}
	return out
}

func filterTitlesAgainstPhrase(titles []string, phrase string) []string {
	if len(titles) == 0 || phrase == "" {
		return titles
	}
	lp := strings.ToLower(strings.TrimSpace(phrase))
	var out []string
	for _, t := range titles {
		lt := strings.ToLower(strings.TrimSpace(t))
		if lt != "" && (lt == lp || containsWholePhrase(lp, lt)) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func isLikelyOffTopic(lower string) bool {
	for _, m := range movieIndicators {
		if containsWholePhrase(lower, m) {
			return false
		}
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
	for word, base := range spanishDecadeWords {
		if containsWholePhrase(lower, "los "+word) || containsWholePhrase(lower, "años "+word) || containsWholePhrase(lower, "anos "+word) {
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
		clean := strings.Trim(raw, "¿?¡!.,:;()[]\"'«»")
		if clean == "" {
			flush()
			continue
		}
		first := firstRune(clean)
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

func buildHeuristicSearchQuery(lower, matchedGenreKW string) string {
	cleaned := lower
	if matchedGenreKW != "" {
		cleaned = removeWholePhrase(cleaned, matchedGenreKW)
	}
	cleaned = decadeRe.ReplaceAllString(cleaned, " ")
	cleaned = yearRe.ReplaceAllString(cleaned, " ")
	for word := range spanishDecadeWords {
		cleaned = removeWholePhrase(cleaned, word)
	}

	tokens := wordRe.FindAllString(cleaned, -1)
	var out []string
	seen := make(map[string]struct{})
	for _, tok := range tokens {
		if _, stop := queryStopwords[tok]; stop {
			continue
		}
		if yearRe.MatchString(tok) || isShortNumber(tok) {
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

func removeWholePhrase(lower, phrase string) string {
	if phrase == "" {
		return lower
	}
	for {
		idx := strings.Index(lower, phrase)
		if idx < 0 {
			return lower
		}
		absEnd := idx + len(phrase)
		leftOK := idx == 0 || !isWordRune(lastRune(lower[:idx]))
		rightOK := absEnd == len(lower) || !isWordRune(firstRune(lower[absEnd:]))
		if leftOK && rightOK {
			lower = lower[:idx] + " " + lower[absEnd:]
		} else {
			// Avanza si era subcadena interna.
			return lower[:absEnd] + removeWholePhrase(lower[absEnd:], phrase)
		}
	}
}

func isShortNumber(tok string) bool {
	if len(tok) == 0 || len(tok) > 2 {
		return false
	}
	for _, r := range tok {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
