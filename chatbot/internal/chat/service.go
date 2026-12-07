package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"dcic-flix26/chatbot/internal/clients"
)

const (
	defaultStep1Timeout = 5 * time.Second
	maxCatalogMovies    = 8
	maxHistoryTurns     = 6
)

// TurnInput contiene los datos validados de un turno de chat.
type TurnInput struct {
	Message string
	History []clients.ChatMessage
	UserID  string
	Lang    string
}

// TurnOutput es la respuesta fundamentada con tarjetas de películas reales.
type TurnOutput struct {
	Reply  string                 `json:"reply"`
	Movies []clients.MovieSummary `json:"movies"`
}

// Service orquesta el pipeline RAG anti-alucinación en 2 pasos LLM + recuperación concurrente.
type Service struct {
	catalog      clients.CatalogClient
	recommender  clients.RecommenderClient
	llm          clients.LLMAdapterClient
	logger       *slog.Logger
	step1Timeout time.Duration
}

// New crea el servicio de chat.
func New(
	catalog clients.CatalogClient,
	recommender clients.RecommenderClient,
	llm clients.LLMAdapterClient,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		catalog:      catalog,
		recommender:  recommender,
		llm:          llm,
		logger:       logger,
		step1Timeout: defaultStep1Timeout,
	}
}

// Turn ejecuta extracción de intención -> recuperación acotada -> generación con filtro anti-alucinación.
func (s *Service) Turn(ctx context.Context, input TurnInput) (TurnOutput, error) {
	lang := "es"
	if input.Lang == "en" {
		lang = "en"
	}

	plan, usedHeuristic := s.extractIntent(ctx, input)
	if plan.Intent == "off_topic" {
		s.logger.Info("chat off-topic redirect", "lang", lang, "heuristic", usedHeuristic)
		return TurnOutput{
			Reply:  offTopicReply(lang),
			Movies: []clients.MovieSummary{},
		}, nil
	}

	movies, err := s.retrieveMovies(ctx, input, plan)
	if err != nil {
		return TurnOutput{}, err
	}
	if len(movies) == 0 {
		s.logger.Info("chat no catalog matches", "lang", lang, "intent", plan.Intent)
		return TurnOutput{
			Reply:  noResultsReply(lang),
			Movies: []clients.MovieSummary{},
		}, nil
	}

	retrievedByID := make(map[string]clients.MovieDetail, len(movies))
	for _, m := range movies {
		retrievedByID[m.ID] = m
	}

	recentHistory := input.History
	if len(recentHistory) > maxHistoryTurns {
		recentHistory = recentHistory[len(recentHistory)-maxHistoryTurns:]
	}
	msgs := make([]clients.ChatMessage, 0, len(recentHistory)+1)
	msgs = append(msgs, recentHistory...)
	msgs = append(msgs, clients.ChatMessage{Role: "user", Content: input.Message})

	resp, err := s.llm.Chat(ctx, clients.ChatRequest{
		System:     generationSystemPrompt(lang, buildCatalogContext(movies)),
		Messages:   msgs,
		JSONSchema: answerJSONSchema,
		MaxTokens:  380,
	})
	if err != nil {
		return TurnOutput{}, err
	}

	reply, selectedIDs := parseAnswerAndFilterIDs(resp.Content, movies, retrievedByID)
	reply, selectedIDs = ensureConversationalReply(reply, selectedIDs, movies, retrievedByID, lang)
	selectedMovies := make([]clients.MovieSummary, 0, len(selectedIDs))
	for _, id := range selectedIDs {
		if detail, ok := retrievedByID[id]; ok {
			selectedMovies = append(selectedMovies, detail.ToSummary())
		}
	}

	s.logger.Info("chat turn completed",
		"lang", lang,
		"intent", plan.Intent,
		"heuristic", usedHeuristic,
		"retrieved", len(movies),
		"returned", len(selectedMovies),
		"provider", resp.Provider,
	)
	return TurnOutput{
		Reply:  reply,
		Movies: selectedMovies,
	}, nil
}

func (s *Service) extractIntent(ctx context.Context, input TurnInput) (IntentExtraction, bool) {
	stepCtx, cancel := context.WithTimeout(ctx, s.step1Timeout)
	defer cancel()

	resp, err := s.llm.Chat(stepCtx, clients.ChatRequest{
		System:     intentSystemPrompt,
		Messages:   []clients.ChatMessage{{Role: "user", Content: input.Message}},
		JSONSchema: intentJSONSchema,
		MaxTokens:  180,
	})
	if err != nil {
		s.logger.Warn("step1 intent extraction failed; using heuristic", "err", err.Error())
		return ExtractHeuristic(input.Message, input.UserID != ""), true
	}

	cleaned := stripJSONCodeFence(resp.Content)
	var parsed IntentExtraction
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil || parsed.Intent == "" {
		s.logger.Warn("step1 intent extraction unreadable; using heuristic")
		return ExtractHeuristic(input.Message, input.UserID != ""), true
	}

	parsed.Genre = NormalizeGenre(parsed.Genre)
	if parsed.YearFrom < 1880 || parsed.YearFrom > 2100 {
		parsed.YearFrom = 0
	}
	if parsed.YearTo < 1880 || parsed.YearTo > 2100 {
		parsed.YearTo = 0
	}
	if parsed.YearFrom > 0 && parsed.YearTo > 0 && parsed.YearFrom > parsed.YearTo {
		parsed.YearFrom, parsed.YearTo = parsed.YearTo, parsed.YearFrom
	}
	if len(parsed.Titles) > 3 {
		parsed.Titles = parsed.Titles[:3]
	}

	heur := ExtractHeuristic(input.Message, input.UserID != "")
	if parsed.Intent != "off_topic" {
		// Un modelo chico (o un prompt ambiguo "películas de Christopher Nolan") puede meter un
		// director o recorte parcial ("Christopher") en Titles en lugar de search_query_en.
		if IsFilteredTopicQuery(input.Message) && (resp.Provider == "local" || len(parsed.Titles) > 0) {
			parsed.Titles = nil
			if parsed.Intent == "compare" || parsed.Intent == "details" {
				parsed.Intent = "search"
			}
		}
		if heur.SearchQueryEN != "" && (strings.TrimSpace(parsed.SearchQueryEN) == "" || (resp.Provider == "local" && !containsAllWords(parsed.SearchQueryEN, heur.SearchQueryEN))) {
			parsed.SearchQueryEN = heur.SearchQueryEN
		}
		if resp.Provider == "local" && parsed.Genre == "" && heur.Genre != "" {
			parsed.Genre = heur.Genre
		}
		if resp.Provider == "local" && parsed.YearFrom == 0 && parsed.YearTo == 0 && (heur.YearFrom > 0 || heur.YearTo > 0) {
			parsed.YearFrom = heur.YearFrom
			parsed.YearTo = heur.YearTo
		}
	}
	return parsed, false
}

func containsAllWords(haystack, needle string) bool {
	h := strings.ToLower(haystack)
	for _, w := range strings.Fields(strings.ToLower(needle)) {
		if !strings.Contains(h, w) {
			return false
		}
	}
	return true
}

func (s *Service) retrieveMovies(ctx context.Context, input TurnInput, plan IntentExtraction) ([]clients.MovieDetail, error) {
	var (
		wg            sync.WaitGroup
		mu            sync.Mutex
		titleSummaries []clients.MovieSummary
		searchHits    []clients.ScoredMovie
		userRecs      []clients.ScoredMovie
		depErrs       int
		attempts      int
	)

	// 1. Búsqueda directa de títulos mencionados en catalog-api.
	for _, title := range plan.Titles {
		clean := strings.TrimSpace(title)
		if clean == "" {
			continue
		}
		attempts++
		wg.Add(1)
		go func(q string) {
			defer wg.Done()
			items, err := s.catalog.ListMovies(ctx, q, "", 3)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				depErrs++
				return
			}
			titleSummaries = append(titleSummaries, items...)
		}(clean)
	}

	// 2. Búsqueda temática/por filtros en recommender /v1/search.
	queryEN := strings.TrimSpace(plan.SearchQueryEN)
	if queryEN == "" && plan.Genre != "" {
		queryEN = strings.ToLower(plan.Genre)
	}
	if queryEN == "" && len(plan.Titles) == 0 && !plan.UseUserRecs && plan.YearFrom == 0 && plan.YearTo == 0 {
		queryEN = buildHeuristicSearchQuery(strings.ToLower(input.Message))
	}
	if queryEN != "" || plan.Genre != "" || plan.YearFrom > 0 || plan.YearTo > 0 {
		attempts++
		wg.Add(1)
		go func() {
			defer wg.Done()
			var yf, yt *int
			if plan.YearFrom > 0 {
				v := plan.YearFrom
				yf = &v
			}
			if plan.YearTo > 0 {
				v := plan.YearTo
				yt = &v
			}
			hits, err := s.recommender.Search(ctx, clients.SearchParams{
				Query:    queryEN,
				Genre:    plan.Genre,
				YearFrom: yf,
				YearTo:   yt,
				Limit:    maxCatalogMovies,
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				depErrs++
				return
			}
			searchHits = hits
		}()
	}

	// 3. Recomendaciones personalizadas cuando hay user_id válido.
	if input.UserID != "" && (plan.UseUserRecs || plan.Intent == "recommend") {
		attempts++
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs, err := s.recommender.GetUserRecommendations(ctx, input.UserID, maxCatalogMovies)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				depErrs++
				return
			}
			userRecs = recs
		}()
	}

	wg.Wait()

	// 4. Similares si se pidió "similar" sobre una película encontrada.
	var similarHits []clients.ScoredMovie
	if plan.Intent == "similar" && len(titleSummaries) > 0 {
		attempts++
		if sim, err := s.recommender.GetSimilarMovies(ctx, titleSummaries[0].ID, maxCatalogMovies); err == nil {
			similarHits = sim
		} else {
			depErrs++
		}
	}

	orderedIDs := collectUniqueIDs(titleSummaries, similarHits, searchHits, userRecs, maxCatalogMovies)
	if len(orderedIDs) == 0 && attempts > 0 && depErrs == attempts {
		return nil, clients.ErrDependencyUnavailable
	}
	if len(orderedIDs) == 0 && plan.Genre != "" {
		if fallbackItems, err := s.catalog.ListMovies(ctx, "", plan.Genre, maxCatalogMovies); err == nil {
			orderedIDs = collectUniqueIDs(fallbackItems, nil, nil, nil, maxCatalogMovies)
		}
	}
	if len(orderedIDs) == 0 {
		return nil, nil
	}

	detailsMap, err := s.catalog.GetMoviesByIDs(ctx, orderedIDs)
	if err != nil {
		if errors.Is(err, clients.ErrDependencyUnavailable) {
			return nil, err
		}
		return nil, nil
	}

	movies := make([]clients.MovieDetail, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		if d, ok := detailsMap[id]; ok {
			movies = append(movies, d)
		}
	}
	return movies, nil
}

func collectUniqueIDs(
	summaries []clients.MovieSummary,
	similar []clients.ScoredMovie,
	search []clients.ScoredMovie,
	userRecs []clients.ScoredMovie,
	limit int,
) []string {
	ids := make([]string, 0, limit)
	seen := make(map[string]struct{}, limit)
	add := func(id string) {
		if len(ids) >= limit || id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, m := range summaries {
		add(m.ID)
	}
	for _, s := range similar {
		add(s.MovieID)
	}
	for _, s := range search {
		add(s.MovieID)
	}
	for _, s := range userRecs {
		add(s.MovieID)
	}
	return ids
}

func parseAnswerAndFilterIDs(raw string, retrieved []clients.MovieDetail, byID map[string]clients.MovieDetail) (string, []string) {
	cleaned := stripJSONCodeFence(raw)
	var parsed struct {
		Reply    string   `json:"reply"`
		MovieIDs []string `json:"movie_ids"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err == nil && strings.TrimSpace(parsed.Reply) != "" {
		reply := strings.TrimSpace(parsed.Reply)
		filtered := filterValidIDs(parsed.MovieIDs, byID)
		if len(filtered) == 0 {
			filtered = matchMentionedTitles(reply, retrieved)
		}
		return reply, filtered
	}

	// Fallback para modelos locales pequeños que responden texto plano en lugar del JSON.
	reply := strings.TrimSpace(raw)
	return reply, matchMentionedTitles(reply, retrieved)
}

// ensureConversationalReply evita respuestas secas (solo título) o desalineadas entre el texto
// y las tarjetas seleccionadas cuando un modelo chico falla en seguir las instrucciones.
func ensureConversationalReply(
	reply string,
	selectedIDs []string,
	retrieved []clients.MovieDetail,
	byID map[string]clients.MovieDetail,
	lang string,
) (string, []string) {
	lowerReply := strings.ToLower(reply)
	hasMatchingSelectedTitle := false
	for _, id := range selectedIDs {
		if m, ok := byID[id]; ok {
			title := strings.TrimSpace(m.Title)
			if len(title) >= 2 && strings.Contains(lowerReply, strings.ToLower(title)) {
				hasMatchingSelectedTitle = true
				break
			}
		}
	}

	tooShort := len(strings.Fields(reply)) < 8
	mismatch := len(selectedIDs) > 0 && !hasMatchingSelectedTitle
	if !tooShort && !mismatch {
		return reply, selectedIDs
	}

	var chosen []clients.MovieDetail
	chosenIDs := make([]string, 0, 3)
	for _, id := range selectedIDs {
		if m, ok := byID[id]; ok {
			chosen = append(chosen, m)
			chosenIDs = append(chosenIDs, m.ID)
			if len(chosen) >= 3 {
				break
			}
		}
	}
	if len(chosen) == 0 {
		for _, m := range retrieved {
			chosen = append(chosen, m)
			chosenIDs = append(chosenIDs, m.ID)
			if len(chosen) >= 3 {
				break
			}
		}
	}
	if len(chosen) == 0 {
		return reply, selectedIDs
	}

	return buildGroundedConversationalReply(chosen, lang), chosenIDs
}

func buildGroundedConversationalReply(movies []clients.MovieDetail, lang string) string {
	var b strings.Builder
	if lang == "en" {
		if len(movies) == 1 {
			b.WriteString("Here is what I found in the catalog: ")
		} else {
			b.WriteString("Here are some solid matches from the catalog: ")
		}
	} else {
		if len(movies) == 1 {
			b.WriteString("Esto es lo que encontré en el catálogo para vos: ")
		} else {
			b.WriteString("Encontré estas opciones en el catálogo que van muy bien con lo que buscás: ")
		}
	}

	for i, m := range movies {
		if i > 0 {
			b.WriteString(" ")
		}
		b.WriteString(formatMovieHighlight(m, lang))
	}

	if lang == "en" {
		b.WriteString(" Would you like to narrow it down by another decade, director, or vibe?")
	} else {
		b.WriteString(" ¿Querés que afinemos por otra década, algún director en particular o el tono que tenés ganas de ver?")
	}
	return b.String()
}

var genreLabelsES = map[string]string{
	"Action":      "Acción",
	"Adventure":   "Aventura",
	"Animation":   "Animación",
	"Biography":   "Biografía",
	"Comedy":      "Comedia",
	"Crime":       "Crimen",
	"Documentary": "Documental",
	"Drama":       "Drama",
	"Family":      "Familia",
	"Fantasy":     "Fantasía",
	"Film-Noir":   "Cine negro",
	"History":     "Historia",
	"Horror":      "Terror",
	"Music":       "Música",
	"Musical":     "Musical",
	"Mystery":     "Misterio",
	"News":        "Noticias",
	"Reality-TV":  "Reality TV",
	"Romance":     "Romance",
	"Sci-Fi":      "Ciencia ficción",
	"Short":       "Cortometraje",
	"Sport":       "Deporte",
	"Talk-Show":   "Talk show",
	"Thriller":    "Suspenso",
	"War":         "Guerra",
	"Western":     "Western",
}

func formatMovieHighlight(m clients.MovieDetail, lang string) string {
	var b strings.Builder
	b.WriteString(m.Title)
	if m.Year != nil {
		fmt.Fprintf(&b, " (%d)", *m.Year)
	}
	var meta []string
	if len(m.Directors) > 0 {
		if lang == "en" {
			meta = append(meta, "directed by "+m.Directors[0])
		} else {
			meta = append(meta, "dirigida por "+m.Directors[0])
		}
	}
	if len(m.Genres) > 0 {
		genres := limitSlice(m.Genres, 2)
		if lang == "es" {
			translated := make([]string, len(genres))
			for i, g := range genres {
				if es, ok := genreLabelsES[g]; ok {
					translated[i] = es
				} else {
					translated[i] = g
				}
			}
			meta = append(meta, strings.Join(translated, " y "))
		} else {
			meta = append(meta, strings.Join(genres, "/"))
		}
	}
	if m.IMDB.Rating != nil {
		fmt.Fprintf(&metaRating{&meta}, "%.1f", *m.IMDB.Rating)
	}
	if len(meta) > 0 {
		b.WriteString(" — ")
		b.WriteString(strings.Join(meta, ", "))
	}
	// En español evitamos pegar la sinopsis cruda en inglés del catálogo cuando cae a respaldo local.
	if lang == "en" {
		plot := strings.TrimSpace(m.Plot)
		if plot == "" && m.Fullplot != nil {
			plot = strings.TrimSpace(*m.Fullplot)
		}
		plot = trimAtSentence(strings.Join(strings.Fields(plot), " "), 160)
		if plot != "" {
			b.WriteString(": ")
			b.WriteString(strings.TrimRight(plot, "."))
		}
	}
	b.WriteByte('.')
	return b.String()
}

func trimAtSentence(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	cut := string(runes[:limit])
	if idx := strings.LastIndexAny(cut, ".!?"); idx >= limit/2 {
		return strings.TrimSpace(cut[:idx+1])
	}
	return truncateRunes(text, limit)
}

type metaRating struct {
	target *[]string
}

func (mr *metaRating) Write(p []byte) (int, error) {
	*mr.target = append(*mr.target, "IMDb "+string(p))
	return len(p), nil
}

func filterValidIDs(rawIDs []string, byID map[string]clients.MovieDetail) []string {
	out := make([]string, 0, len(rawIDs))
	seen := make(map[string]struct{}, len(rawIDs))
	for _, id := range rawIDs {
		id = strings.TrimSpace(id)
		if _, exists := byID[id]; !exists {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func matchMentionedTitles(reply string, retrieved []clients.MovieDetail) []string {
	lowerReply := strings.ToLower(reply)
	var out []string
	for _, m := range retrieved {
		title := strings.TrimSpace(m.Title)
		if len(title) >= 3 && strings.Contains(lowerReply, strings.ToLower(title)) {
			out = append(out, m.ID)
		}
	}
	return out
}

func stripJSONCodeFence(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	return strings.TrimSpace(trimmed)
}
