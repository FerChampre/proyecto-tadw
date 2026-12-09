package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"dcic-flix26/chatbot/internal/clients"
)

const (
	defaultStep1Timeout = 10 * time.Second
	maxCatalogMovies    = 5
	maxSearchCandidates = 12
	maxStep1History     = 2
	maxHistoryTurns     = 6
)

var (
	replyYearRe      = regexp.MustCompile(`\((\d{4})\)`)
	replyTitleYearRe = regexp.MustCompile(`([A-ZÁÉÍÓÚÑ][A-Za-zÁÉÍÓÚÑáéíóúñ0-9'&:\- ]{1,48}?)\s*\((\d{4})\)`)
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

// Turn ejecuta extracción de intención -> recuperación acotada -> generación con verificador anti-alucinación.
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
		MaxTokens:  170,
	})
	if err != nil {
		return TurnOutput{}, err
	}

	reply, selectedIDs := parseAnswerAndFilterIDs(resp.Content, movies, retrievedByID)
	reply, selectedIDs, grounded := verifyAndGroundReply(plan, reply, selectedIDs, movies, retrievedByID, lang)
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
		"grounded_fallback", grounded,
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

	step1History := input.History
	if len(step1History) > maxStep1History {
		step1History = step1History[len(step1History)-maxStep1History:]
	}
	step1Msgs := make([]clients.ChatMessage, 0, len(step1History)+1)
	step1Msgs = append(step1Msgs, step1History...)
	step1Msgs = append(step1Msgs, clients.ChatMessage{Role: "user", Content: input.Message})

	resp, err := s.llm.Chat(stepCtx, clients.ChatRequest{
		System:     intentSystemPrompt,
		Messages:   step1Msgs,
		JSONSchema: intentJSONSchema,
		MaxTokens:  80,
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
	if len(parsed.People) > 3 {
		parsed.People = parsed.People[:3]
	}

	heur := ExtractHeuristic(input.Message, input.UserID != "")
	if heur.Intent == "off_topic" {
		return heur, true
	}
	if parsed.Intent != "off_topic" {
		if heur.Intent == "compare" {
			parsed.Intent = "compare"
			parsed.Titles = mergeUniqueTitles(parsed.Titles, heur.Titles, 3)
		} else if heur.Intent == "similar" && (parsed.Intent == "search" || parsed.Intent == "similar") && len(heur.Titles) > 0 {
			parsed.Intent = "similar"
			parsed.Titles = mergeUniqueTitles(parsed.Titles, heur.Titles[:1], 3)
			parsed.People = filterTitlesAgainstPeople(parsed.People, parsed.Titles)
		} else if parsed.Intent == "similar" && len(parsed.Titles) > 0 {
			parsed.People = filterTitlesAgainstPeople(parsed.People, parsed.Titles)
		}

		if resp.Provider == "local" {
			recentLower := strings.ToLower(recentUserText(input.Message, input.History, 2))
			if g, _ := extractGenre(recentLower); g == "" {
				parsed.Genre = ""
			}
			if ryf, ryt := extractYearRange(recentLower); ryf == 0 && ryt == 0 {
				parsed.YearFrom = 0
				parsed.YearTo = 0
			}
			parsed.People = filterMentionedInText(parsed.People, recentLower)
			parsed.Titles = filterMentionedInText(parsed.Titles, recentLower)
		}

		if parsed.Genre == "" && heur.Genre != "" {
			parsed.Genre = heur.Genre
		}
		if parsed.YearFrom == 0 && parsed.YearTo == 0 && (heur.YearFrom > 0 || heur.YearTo > 0) {
			parsed.YearFrom = heur.YearFrom
			parsed.YearTo = heur.YearTo
		}
		if len(parsed.People) == 0 && len(heur.People) > 0 {
			parsed.People = heur.People
		}
		if len(parsed.People) > 0 {
			parsed.Titles = filterTitlesAgainstPeople(parsed.Titles, parsed.People)
		}
		if IsFilteredTopicQuery(input.Message) && !quotedTitleRe.MatchString(input.Message) && (resp.Provider == "local" || len(parsed.Titles) > 0) {
			parsed.Titles = nil
			if parsed.Intent == "compare" || parsed.Intent == "details" {
				parsed.Intent = "search"
			}
		}

		parsed.SearchQueryEN = sanitizeSearchQueryEN(parsed.SearchQueryEN, parsed.Genre, parsed.YearFrom > 0 || parsed.YearTo > 0)
		if parsed.SearchQueryEN == "" && heur.SearchQueryEN != "" {
			parsed.SearchQueryEN = heur.SearchQueryEN
		} else if resp.Provider == "local" && isTruncatedPersonQuery(parsed.SearchQueryEN, heur.People) {
			parsed.SearchQueryEN = heur.SearchQueryEN
		}
		if parsed.Intent == "recommend" && heur.Intent == "recommend" && input.UserID != "" {
			parsed.UseUserRecs = true
		}
	}
	return parsed, false
}

func mergeUniqueTitles(base, extra []string, max int) []string {
	var out []string
	seen := make(map[string]struct{}, max)
	add := func(t string) {
		clean := strings.TrimSpace(t)
		if clean == "" || len(out) >= max {
			return
		}
		k := strings.ToLower(clean)
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		out = append(out, clean)
	}
	for _, t := range base {
		add(t)
	}
	for _, t := range extra {
		add(t)
	}
	return out
}

func recentUserText(current string, history []clients.ChatMessage, maxPrevUser int) string {
	var parts []string
	count := 0
	for i := len(history) - 1; i >= 0 && count < maxPrevUser; i-- {
		if history[i].Role == "user" && strings.TrimSpace(history[i].Content) != "" {
			parts = append(parts, history[i].Content)
			count++
		}
	}
	parts = append(parts, current)
	return strings.Join(parts, " ")
}

func filterMentionedInText(items []string, recentLower string) []string {
	if len(items) == 0 || strings.TrimSpace(recentLower) == "" {
		return nil
	}
	var out []string
	for _, raw := range items {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		matched := false
		for _, tok := range strings.Fields(strings.ToLower(clean)) {
			if len([]rune(tok)) >= 3 && containsWholePhrase(recentLower, tok) {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, clean)
		}
	}
	return out
}

func sanitizeSearchQueryEN(raw, genre string, hasYears bool) string {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if cleaned == "" {
		return ""
	}
	if hasYears {
		cleaned = decadeRe.ReplaceAllString(cleaned, " ")
		cleaned = yearRe.ReplaceAllString(cleaned, " ")
	}
	if genre != "" {
		cleaned = removeWholePhrase(cleaned, strings.ToLower(genre))
		for _, gk := range genreKeywords {
			if gk.genre == genre {
				cleaned = removeWholePhrase(cleaned, gk.keyword)
			}
		}
	}
	var out []string
	for _, tok := range strings.Fields(cleaned) {
		if hasYears && isShortNumber(tok) {
			continue
		}
		out = append(out, tok)
	}
	return strings.Join(out, " ")
}

func isTruncatedPersonQuery(queryEN string, heurPeople []string) bool {
	q := strings.ToLower(strings.TrimSpace(queryEN))
	if q == "" || len(heurPeople) == 0 {
		return false
	}
	for _, p := range heurPeople {
		lp := strings.ToLower(strings.TrimSpace(p))
		if lp != "" && lp != q && strings.Contains(lp, q) {
			return true
		}
	}
	return false
}

func (s *Service) retrieveMovies(ctx context.Context, input TurnInput, plan IntentExtraction) ([]clients.MovieDetail, error) {
	var (
		wg             sync.WaitGroup
		mu             sync.Mutex
		perTitleHits   = make([][]clients.MovieSummary, len(plan.Titles))
		missingTitles  []string
		searchHits     []clients.ScoredMovie
		userRecs       []clients.ScoredMovie
		depErrs        int
		attempts       int
	)

	// 1. Búsqueda directa de títulos mencionados en catalog-api.
	for i, title := range plan.Titles {
		clean := strings.TrimSpace(title)
		if clean == "" {
			continue
		}
		attempts++
		wg.Add(1)
		go func(idx int, q string) {
			defer wg.Done()
			items, err := s.catalog.ListMovies(ctx, q, "", 8)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				depErrs++
				return
			}
			sortTitleMatches(items, q)
			perTitleHits[idx] = items
			if len(items) == 0 {
				missingTitles = append(missingTitles, q)
			}
		}(i, clean)
	}

	// 2. Escalera progresiva de búsqueda en recommender /v1/search (personas + temática + filtros).
	combinedQuery := buildCombinedRecommenderQuery(plan)
	if combinedQuery != "" || plan.Genre != "" || plan.YearFrom > 0 || plan.YearTo > 0 {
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
				Query:    combinedQuery,
				Genre:    plan.Genre,
				YearFrom: yf,
				YearTo:   yt,
				Limit:    maxSearchCandidates,
			})
			if err != nil {
				mu.Lock()
				depErrs++
				mu.Unlock()
				return
			}

			// Paso 2B: si se filtró por persona + tema y devolvió pocos resultados, relajar al nombre de la persona manteniendo filtros.
			if len(hits) < 3 && len(plan.People) > 0 && strings.TrimSpace(plan.SearchQueryEN) != "" {
				peopleOnly := strings.Join(plan.People, " ")
				if !strings.EqualFold(peopleOnly, combinedQuery) {
					if relaxed, rErr := s.recommender.Search(ctx, clients.SearchParams{
						Query:    peopleOnly,
						Genre:    plan.Genre,
						YearFrom: yf,
						YearTo:   yt,
						Limit:    maxSearchCandidates,
					}); rErr == nil {
						hits = mergeScoredMovies(hits, relaxed, maxSearchCandidates)
					}
				}
			}

			// Paso 2C: si el texto temático dio 0 resultados pero hay filtros estructurados (género/años), relajar q="" conservando los filtros.
			if len(hits) == 0 && combinedQuery != "" && len(plan.People) == 0 && (plan.Genre != "" || yf != nil || yt != nil) {
				if relaxed, rErr := s.recommender.Search(ctx, clients.SearchParams{
					Query:    "",
					Genre:    plan.Genre,
					YearFrom: yf,
					YearTo:   yt,
					Limit:    maxSearchCandidates,
				}); rErr == nil {
					hits = relaxed
				}
			}

			mu.Lock()
			searchHits = hits
			mu.Unlock()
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

	// Respaldo en recommender para títulos que catalog-api no encontró o para detectar actores mal puestos en Titles.
	if len(missingTitles) > 0 {
		for _, mt := range missingTitles {
			if hits, err := s.recommender.Search(ctx, clients.SearchParams{
				Query: mt,
				Limit: maxCatalogMovies,
			}); err == nil {
				searchHits = mergeScoredMovies(searchHits, hits, maxSearchCandidates)
			}
		}
	}

	// 4. Similares si se pidió "similar" sobre una película encontrada.
	var similarHits []clients.ScoredMovie
	titleSummaries := flattenTitleHits(perTitleHits, plan.Intent == "compare")
	if plan.Intent == "similar" {
		var seedID string
		if len(titleSummaries) > 0 {
			seedID = titleSummaries[0].ID
		} else if len(searchHits) > 0 {
			seedID = searchHits[0].MovieID
		}
		if seedID != "" {
			attempts++
			if sim, err := s.recommender.GetSimilarMovies(ctx, seedID, maxCatalogMovies); err == nil {
				similarHits = sim
			} else {
				depErrs++
			}
		}
	}

	orderedIDs := collectUniqueIDs(titleSummaries, similarHits, searchHits, userRecs, maxSearchCandidates)
	if len(orderedIDs) == 0 && attempts > 0 && depErrs == attempts {
		return nil, clients.ErrDependencyUnavailable
	}

	// Respaldo para pedidos abiertos anónimos ("¿qué me recomendás ver hoy?").
	if len(orderedIDs) == 0 && (plan.Intent == "recommend" || plan.UseUserRecs) && len(plan.Titles) == 0 && len(plan.People) == 0 && plan.Genre == "" && plan.YearFrom == 0 && plan.YearTo == 0 {
		if recs, err := s.recommender.GetUserRecommendations(ctx, "__popular__", maxCatalogMovies); err == nil {
			orderedIDs = collectUniqueIDs(nil, nil, nil, recs, maxCatalogMovies)
		}
	}

	if len(orderedIDs) == 0 && strings.TrimSpace(input.Message) != "" && len(plan.People) == 0 && plan.Genre == "" && plan.YearFrom == 0 && plan.YearTo == 0 {
		if kw := s.translateSearchKeywordsEN(ctx, input.Message); kw != "" && !strings.EqualFold(kw, combinedQuery) {
			if hits, err := s.recommender.Search(ctx, clients.SearchParams{
				Query: kw,
				Limit: maxSearchCandidates,
			}); err == nil && len(hits) > 0 {
				orderedIDs = collectUniqueIDs(nil, nil, hits, nil, maxSearchCandidates)
			}
		}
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

	movies = applyPostRetrievalFilters(movies, plan)
	if len(movies) > maxCatalogMovies {
		movies = movies[:maxCatalogMovies]
	}
	return movies, nil
}

func (s *Service) translateSearchKeywordsEN(ctx context.Context, message string) string {
	tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	resp, err := s.llm.Chat(tCtx, clients.ChatRequest{
		System:    "Convert this movie request into 2 to 4 simple English search keywords (lowercase, space-separated, no punctuation) suitable for searching an English IMDb movie catalog.",
		Messages:  []clients.ChatMessage{{Role: "user", Content: message}},
		MaxTokens: 32,
	})
	if err != nil {
		return ""
	}
	var cleaned []string
	for _, tok := range strings.Fields(strings.ToLower(strings.TrimSpace(resp.Content))) {
		tok = strings.Trim(tok, ".,;:!?\"'()[]{}`")
		if tok != "" {
			cleaned = append(cleaned, tok)
			if len(cleaned) >= 4 {
				break
			}
		}
	}
	return strings.Join(cleaned, " ")
}

func buildCombinedRecommenderQuery(plan IntentExtraction) string {
	var parts []string
	seen := make(map[string]struct{})
	addTokens := func(s string) {
		for _, tok := range strings.Fields(strings.ToLower(strings.TrimSpace(s))) {
			if _, ok := seen[tok]; ok {
				continue
			}
			seen[tok] = struct{}{}
			parts = append(parts, tok)
		}
	}
	for _, p := range plan.People {
		addTokens(p)
	}
	addTokens(plan.SearchQueryEN)
	return strings.Join(parts, " ")
}

func sortTitleMatches(items []clients.MovieSummary, query string) {
	q := strings.ToLower(strings.TrimSpace(query))
	rank := func(title string) int {
		t := strings.ToLower(strings.TrimSpace(title))
		if t == q {
			return 0
		}
		if strings.HasPrefix(t, q) {
			return 1
		}
		return 2
	}
	sort.SliceStable(items, func(i, j int) bool {
		return rank(items[i].Title) < rank(items[j].Title)
	})
}

func flattenTitleHits(perTitle [][]clients.MovieSummary, interleaveFirst bool) []clients.MovieSummary {
	if !interleaveFirst || len(perTitle) < 2 {
		var out []clients.MovieSummary
		for _, list := range perTitle {
			out = append(out, list...)
		}
		return out
	}
	var out []clients.MovieSummary
	// Para compare, garantizamos el mejor resultado de cada título en los primeros lugares.
	for _, list := range perTitle {
		if len(list) > 0 {
			out = append(out, list[0])
		}
	}
	for _, list := range perTitle {
		if len(list) > 1 {
			out = append(out, list[1:]...)
		}
	}
	return out
}

func mergeScoredMovies(primary, secondary []clients.ScoredMovie, limit int) []clients.ScoredMovie {
	out := make([]clients.ScoredMovie, 0, minInt(limit, len(primary)+len(secondary)))
	seen := make(map[string]struct{}, limit)
	add := func(m clients.ScoredMovie) {
		if len(out) >= limit || m.MovieID == "" {
			return
		}
		if _, ok := seen[m.MovieID]; ok {
			return
		}
		seen[m.MovieID] = struct{}{}
		out = append(out, m)
	}
	for _, m := range primary {
		add(m)
	}
	for _, m := range secondary {
		add(m)
	}
	return out
}

func applyPostRetrievalFilters(movies []clients.MovieDetail, plan IntentExtraction) []clients.MovieDetail {
	filtered := movies
	if len(plan.People) > 0 {
		var personMatches []clients.MovieDetail
		for _, m := range filtered {
			if matchesAnyPerson(m, plan.People) {
				personMatches = append(personMatches, m)
			}
		}
		if len(personMatches) > 0 {
			filtered = personMatches
		}
	}
	if plan.YearFrom > 0 || plan.YearTo > 0 {
		var yearMatches []clients.MovieDetail
		for _, m := range filtered {
			if m.Year == nil {
				continue
			}
			y := *m.Year
			if (plan.YearFrom == 0 || y >= plan.YearFrom) && (plan.YearTo == 0 || y <= plan.YearTo) {
				yearMatches = append(yearMatches, m)
			}
		}
		if len(yearMatches) > 0 {
			filtered = yearMatches
		}
	}
	return filtered
}

func matchesAnyPerson(m clients.MovieDetail, people []string) bool {
	candidates := make([]string, 0, len(m.Directors)+len(m.Cast))
	for _, d := range m.Directors {
		candidates = append(candidates, strings.ToLower(d))
	}
	for _, c := range m.Cast {
		candidates = append(candidates, strings.ToLower(c))
	}
	for _, rawPerson := range people {
		tokens := strings.Fields(strings.ToLower(strings.TrimSpace(rawPerson)))
		if len(tokens) == 0 {
			continue
		}
		for _, entry := range candidates {
			allMatch := true
			for _, tok := range tokens {
				if !containsWholePhrase(entry, tok) {
					allMatch = false
					break
				}
			}
			if allMatch {
				return true
			}
		}
	}
	return false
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
		MovieIndices []int    `json:"movie_indices"`
		MovieIDs     []string `json:"movie_ids"`
		Reply        string   `json:"reply"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err == nil && strings.TrimSpace(parsed.Reply) != "" {
		reply := strings.TrimSpace(parsed.Reply)
		filtered := mapIndicesToIDs(parsed.MovieIndices, retrieved)
		if len(filtered) == 0 && len(parsed.MovieIDs) > 0 {
			filtered = filterValidIDs(parsed.MovieIDs, byID)
		}
		if len(filtered) == 0 {
			filtered = matchMentionedTitles(reply, retrieved)
		}
		return reply, filtered
	}

	// Fallback para modelos locales pequeños que responden texto plano en lugar del JSON.
	reply := strings.TrimSpace(raw)
	return reply, matchMentionedTitles(reply, retrieved)
}

func mapIndicesToIDs(indices []int, retrieved []clients.MovieDetail) []string {
	if len(indices) == 0 || len(retrieved) == 0 {
		return nil
	}
	out := make([]string, 0, len(indices))
	seen := make(map[string]struct{}, len(indices))
	for _, idx := range indices {
		if idx < 1 || idx > len(retrieved) {
			continue
		}
		id := retrieved[idx-1].ID
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// verifyAndGroundReply valida deterministamente contra [CATALOG CONTEXT] para impedir
// alucinaciones (títulos inventados, años inexistentes, negaciones falsas o fugas de idioma)
// y reconstruye una respuesta conversacional fundamentada si el modelo se desvía.
func verifyAndGroundReply(
	plan IntentExtraction,
	reply string,
	selectedIDs []string,
	retrieved []clients.MovieDetail,
	byID map[string]clients.MovieDetail,
	lang string,
) (string, []string, bool) {
	alignedIDs := pruneUnmentionedIDs(reply, selectedIDs, byID)
	mentionedIDs := matchMentionedTitles(reply, retrieved)
	if len(mentionedIDs) > 0 {
		seen := make(map[string]struct{}, len(alignedIDs)+len(mentionedIDs))
		for _, id := range alignedIDs {
			seen[id] = struct{}{}
		}
		for _, id := range mentionedIDs {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				alignedIDs = append(alignedIDs, id)
			}
		}
	}

	reject := false
	if len(retrieved) > 0 && len(alignedIDs) == 0 {
		reject = true
	} else if len(strings.Fields(reply)) < 8 || containsLeakedJSON(reply) || isTruncatedReply(reply) {
		reject = true
	} else if hasHallucinatedYear(reply, retrieved) || hasUngroundedTitle(reply, retrieved) || hasHallucinatedGenre(reply, retrieved, plan) {
		reject = true
	} else if len(retrieved) > 0 && hasFalseNegativeDenial(reply) {
		reject = true
	} else if lang == "es" && looksLikeEnglish(reply) {
		reject = true
	} else if plan.Intent == "compare" && len(retrieved) >= 2 && !mentionsComparePair(reply, alignedIDs, retrieved[:2]) {
		reject = true
	}

	if !reject {
		return reply, alignedIDs, false
	}

	chosen, chosenIDs := chooseGroundedMovies(plan, alignedIDs, retrieved, byID)
	if len(chosen) == 0 {
		return reply, alignedIDs, false
	}
	return buildGroundedConversationalReply(plan, chosen, lang), chosenIDs, true
}

func pruneUnmentionedIDs(reply string, selectedIDs []string, byID map[string]clients.MovieDetail) []string {
	lowerReply := strings.ToLower(reply)
	var aligned []string
	seen := make(map[string]struct{}, len(selectedIDs))
	for _, id := range selectedIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		if m, ok := byID[id]; ok && mentionsTitle(lowerReply, m.Title) {
			seen[id] = struct{}{}
			aligned = append(aligned, id)
		}
	}
	return aligned
}

func mentionsTitle(lowerReply, rawTitle string) bool {
	title := strings.TrimSpace(rawTitle)
	if title == "" {
		return false
	}
	lt := strings.ToLower(title)
	if len([]rune(lt)) <= 3 {
		return containsWholePhrase(lowerReply, lt)
	}
	return strings.Contains(lowerReply, lt)
}

func containsLeakedJSON(reply string) bool {
	lower := strings.ToLower(reply)
	return strings.Contains(lower, `"movie_indices"`) ||
		strings.Contains(lower, `"movie_ids"`) ||
		strings.Contains(lower, `"reply":`)
}

func isTruncatedReply(reply string) bool {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return true
	}
	last := lastRune(trimmed)
	switch last {
	case '.', '!', '?', '»', '"', '\'', ')':
		return false
	default:
		return true
	}
}

var unambiguousGenrePhrases = []struct {
	phrase    string
	canonical string
}{
	{"ciencia ficción", "Sci-Fi"},
	{"ciencia ficcion", "Sci-Fi"},
	{"sci-fi", "Sci-Fi"},
	{"terror", "Horror"},
	{"horror", "Horror"},
	{"animación", "Animation"},
	{"animacion", "Animation"},
	{"documental", "Documentary"},
	{"documentary", "Documentary"},
	{"musical", "Musical"},
	{"western", "Western"},
}

func hasHallucinatedGenre(reply string, retrieved []clients.MovieDetail, plan IntentExtraction) bool {
	if len(retrieved) == 0 {
		return false
	}
	lower := strings.ToLower(reply)
	for _, gp := range unambiguousGenrePhrases {
		if !containsWholePhrase(lower, gp.phrase) {
			continue
		}
		if strings.EqualFold(plan.Genre, gp.canonical) {
			continue
		}
		found := false
		for _, m := range retrieved {
			for _, g := range m.Genres {
				if strings.EqualFold(strings.TrimSpace(g), gp.canonical) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			return true
		}
	}
	return false
}

func hasHallucinatedYear(reply string, retrieved []clients.MovieDetail) bool {
	validYears := make(map[int]struct{}, len(retrieved))
	for _, m := range retrieved {
		if m.Year != nil {
			validYears[*m.Year] = struct{}{}
		}
	}
	if len(validYears) == 0 {
		return false
	}
	for _, m := range replyYearRe.FindAllStringSubmatch(reply, -1) {
		if len(m) < 2 {
			continue
		}
		y, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if _, ok := validYears[y]; !ok {
			return true
		}
	}
	return false
}

func hasUngroundedTitle(reply string, retrieved []clients.MovieDetail) bool {
	// 1. Pares explícitos "Título (YYYY)" donde el título no pertenece a retrieved.
	for _, m := range replyTitleYearRe.FindAllStringSubmatch(reply, -1) {
		if len(m) < 3 {
			continue
		}
		candLower := strings.ToLower(strings.TrimSpace(m[1]))
		matched := false
		for _, r := range retrieved {
			rt := strings.ToLower(strings.TrimSpace(r.Title))
			if rt != "" && (strings.Contains(candLower, rt) || strings.Contains(rt, candLower)) {
				matched = true
				break
			}
		}
		if !matched {
			return true
		}
	}
	// 2. Frases entrecomilladas que parecen títulos propios no presentes en retrieved.
	for _, m := range quotedTitleRe.FindAllStringSubmatch(reply, -1) {
		if len(m) < 2 {
			continue
		}
		q := strings.TrimSpace(m[1])
		first := firstRune(q)
		if first < 'A' || first > 'Z' {
			continue
		}
		if matchesAnyRetrievedField(q, retrieved) {
			continue
		}
		return true
	}
	return false
}

func matchesAnyRetrievedField(cand string, retrieved []clients.MovieDetail) bool {
	lc := strings.ToLower(cand)
	for _, m := range retrieved {
		if strings.Contains(strings.ToLower(m.Title), lc) || strings.Contains(lc, strings.ToLower(m.Title)) {
			return true
		}
		for _, d := range m.Directors {
			if strings.Contains(strings.ToLower(d), lc) {
				return true
			}
		}
		for _, c := range m.Cast {
			if strings.Contains(strings.ToLower(c), lc) {
				return true
			}
		}
	}
	return false
}

var denialCues = []string{
	"no encontré", "no encontre", "no hay películas", "no hay peliculas", "no tenemos",
	"no cuento con", "no dispongo", "no tengo películas", "no tengo peliculas",
	"no pude encontrar", "no se encontraron", "couldn't find", "no movies found",
	"don't have any", "not in the catalog",
}

func hasFalseNegativeDenial(reply string) bool {
	lower := strings.ToLower(reply)
	for _, cue := range denialCues {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

var (
	enMarkers = map[string]struct{}{
		"the": {}, "and": {}, "with": {}, "this": {}, "that": {}, "movie": {}, "movies": {},
		"film": {}, "directed": {}, "about": {}, "from": {}, "into": {}, "which": {},
		"features": {}, "stars": {}, "plot": {}, "story": {}, "also": {}, "while": {},
		"would": {}, "like": {}, "here": {}, "some": {}, "great": {},
	}
	esMarkers = map[string]struct{}{
		"el": {}, "la": {}, "los": {}, "las": {}, "de": {}, "del": {}, "en": {}, "con": {},
		"por": {}, "para": {}, "una": {}, "uno": {}, "que": {}, "es": {}, "son": {},
		"esta": {}, "este": {}, "estas": {}, "estos": {}, "pero": {}, "como": {},
		"también": {}, "tambien": {}, "película": {}, "pelicula": {}, "películas": {},
		"peliculas": {}, "dirigida": {}, "sobre": {}, "trama": {}, "catálogo": {}, "catalogo": {},
	}
)

func looksLikeEnglish(reply string) bool {
	var enCount, esCount int
	for _, tok := range wordRe.FindAllString(strings.ToLower(reply), -1) {
		if _, ok := enMarkers[tok]; ok {
			enCount++
		}
		if _, ok := esMarkers[tok]; ok {
			esCount++
		}
	}
	return (enCount >= 4 && enCount > esCount*2) || (enCount >= 6 && esCount <= 2)
}

func mentionsComparePair(reply string, alignedIDs []string, pair []clients.MovieDetail) bool {
	lower := strings.ToLower(reply)
	hasID := make(map[string]struct{}, len(alignedIDs))
	for _, id := range alignedIDs {
		hasID[id] = struct{}{}
	}
	for _, m := range pair {
		if !mentionsTitle(lower, m.Title) {
			return false
		}
		if _, ok := hasID[m.ID]; !ok {
			return false
		}
	}
	return true
}

func chooseGroundedMovies(
	plan IntentExtraction,
	alignedIDs []string,
	retrieved []clients.MovieDetail,
	byID map[string]clients.MovieDetail,
) ([]clients.MovieDetail, []string) {
	if plan.Intent == "compare" && len(retrieved) >= 2 {
		return []clients.MovieDetail{retrieved[0], retrieved[1]}, []string{retrieved[0].ID, retrieved[1].ID}
	}
	if plan.Intent == "similar" && len(retrieved) >= 2 {
		limit := minInt(3, len(retrieved)-1)
		chosen := make([]clients.MovieDetail, 0, limit+1)
		chosen = append(chosen, retrieved[0])
		ids := make([]string, 0, limit+1)
		ids = append(ids, retrieved[0].ID)
		for _, m := range retrieved[1 : 1+limit] {
			chosen = append(chosen, m)
			ids = append(ids, m.ID)
		}
		return chosen, ids
	}

	var chosen []clients.MovieDetail
	chosenIDs := make([]string, 0, 3)
	for _, id := range alignedIDs {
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
	return chosen, chosenIDs
}

func buildGroundedConversationalReply(plan IntentExtraction, movies []clients.MovieDetail, lang string) string {
	if plan.Intent == "compare" && len(movies) >= 2 {
		return buildGroundedCompareReply(movies[0], movies[1], lang)
	}
	if plan.Intent == "similar" && len(movies) >= 2 {
		return buildGroundedSimilarReply(movies[0], movies[1:], lang)
	}
	if plan.Intent == "details" && len(movies) >= 1 {
		return buildGroundedDetailsReply(movies[0], lang)
	}

	var b strings.Builder
	if lang == "en" {
		if len(plan.People) > 0 {
			fmt.Fprintf(&b, "Yes, in our catalog you can find %s: ", formatPersonList(plan.People, lang))
		} else if len(movies) == 1 {
			b.WriteString("Here is what I found in the catalog: ")
		} else if criteria := describeCriteria(plan, lang); criteria != "" {
			fmt.Fprintf(&b, "Here are strong %s matches from the catalog: ", criteria)
		} else {
			b.WriteString("Here are some solid picks from the catalog: ")
		}
	} else {
		if len(plan.People) > 0 {
			fmt.Fprintf(&b, "Sí, en el catálogo tenemos títulos con %s: ", formatPersonList(plan.People, lang))
		} else if len(movies) == 1 {
			b.WriteString("Esto es lo que encontré en el catálogo para vos: ")
		} else if criteria := describeCriteria(plan, lang); criteria != "" {
			fmt.Fprintf(&b, "Encontré estas muy buenas opciones de %s en el catálogo: ", criteria)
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
		b.WriteString(" Would you like to explore one in detail or narrow it down by another decade, director, or vibe?")
	} else {
		b.WriteString(" ¿Querés saber más sobre alguna de estas o afinamos por década, director o estilo?")
	}
	return b.String()
}

func buildGroundedCompareReply(a, b clients.MovieDetail, lang string) string {
	sharedDirs := intersectFold(a.Directors, b.Directors)
	sharedGenres := translateGenres(intersectFold(a.Genres, b.Genres), lang)
	sharedCast := intersectFold(a.Cast, b.Cast)

	labelA := formatTitleWithYear(a)
	labelB := formatTitleWithYear(b)

	var out strings.Builder
	if lang == "en" {
		fmt.Fprintf(&out, "Comparing %s and %s: ", labelA, labelB)
		var common []string
		if len(sharedDirs) > 0 {
			common = append(common, "both were directed by "+strings.Join(sharedDirs, ", "))
		}
		if len(sharedGenres) > 0 {
			common = append(common, "both share the genres "+strings.Join(sharedGenres, "/"))
		}
		if len(sharedCast) > 0 {
			common = append(common, "both feature "+strings.Join(limitSlice(sharedCast, 2), ", "))
		}
		if len(common) > 0 {
			out.WriteString(strings.Join(common, "; ") + ". ")
		} else {
			out.WriteString("they come from different directors and creative teams, though both stand out in the catalog. ")
		}
		fmt.Fprintf(&out, "%s (%s) vs. %s (%s). Which one would you like to watch or find similar films to?",
			formatCompareStats(a, lang), a.Title, formatCompareStats(b, lang), b.Title)
		return out.String()
	}

	fmt.Fprintf(&out, "Comparando %s y %s: ", labelA, labelB)
	var common []string
	if len(sharedDirs) > 0 {
		common = append(common, "ambas fueron dirigidas por "+strings.Join(sharedDirs, ", "))
	}
	if len(sharedGenres) > 0 {
		common = append(common, "comparten los géneros "+strings.Join(sharedGenres, " y "))
	}
	if len(sharedCast) > 0 {
		common = append(common, "coinciden en el reparto con "+strings.Join(limitSlice(sharedCast, 2), " y "))
	}
	if len(common) > 0 {
		out.WriteString(strings.Join(common, "; ") + ". ")
	} else {
		out.WriteString("tienen distintos directores y enfoques dentro del catálogo. ")
	}
	fmt.Fprintf(&out, "%s tiene %s, mientras que %s tiene %s. ¿Querés recomendaciones parecidas a alguna de las dos?",
		a.Title, formatCompareStats(a, lang), b.Title, formatCompareStats(b, lang))
	return out.String()
}

func buildGroundedSimilarReply(anchor clients.MovieDetail, matches []clients.MovieDetail, lang string) string {
	var b strings.Builder
	if lang == "en" {
		fmt.Fprintf(&b, "If you liked %s, these catalog picks match its style and genres: ", formatTitleWithYear(anchor))
	} else {
		fmt.Fprintf(&b, "Si te gustó %s, estas opciones del catálogo van muy en esa línea: ", formatTitleWithYear(anchor))
	}
	for i, m := range matches {
		if i > 0 {
			b.WriteString(" ")
		}
		b.WriteString(formatMovieHighlight(m, lang))
	}
	if lang == "en" {
		b.WriteString(" Want me to narrow these down by decade or cast?")
	} else {
		b.WriteString(" ¿Querés que filtremos por década, director o algún otro género?")
	}
	return b.String()
}

func buildGroundedDetailsReply(m clients.MovieDetail, lang string) string {
	var b strings.Builder
	b.WriteString(formatMovieHighlight(m, lang))
	if len(m.Cast) > 0 {
		cast := strings.Join(limitSlice(m.Cast, 3), ", ")
		if lang == "en" {
			fmt.Fprintf(&b, " Starring %s.", cast)
		} else {
			fmt.Fprintf(&b, " El reparto principal incluye a %s.", cast)
		}
	}
	if m.Runtime != nil && *m.Runtime > 0 {
		if lang == "en" {
			fmt.Fprintf(&b, " Runtime: %d min.", *m.Runtime)
		} else {
			fmt.Fprintf(&b, " Duración: %d min.", *m.Runtime)
		}
	}
	if lang == "en" {
		b.WriteString(" Would you like similar recommendations from the catalog?")
	} else {
		b.WriteString(" ¿Querés que te recomiende películas parecidas del catálogo?")
	}
	return b.String()
}

func describeCriteria(plan IntentExtraction, lang string) string {
	var parts []string
	if plan.Genre != "" {
		if lang == "es" {
			if es, ok := genreLabelsES[plan.Genre]; ok {
				parts = append(parts, es)
			} else {
				parts = append(parts, plan.Genre)
			}
		} else {
			parts = append(parts, plan.Genre)
		}
	}
	if plan.YearFrom > 0 && plan.YearTo == plan.YearFrom+9 && plan.YearFrom%10 == 0 {
		if lang == "es" {
			parts = append(parts, fmt.Sprintf("de los años %d", plan.YearFrom%100))
		} else {
			parts = append(parts, fmt.Sprintf("from the %ds", plan.YearFrom))
		}
	} else if plan.YearFrom > 0 && plan.YearTo > 0 {
		if plan.YearFrom == plan.YearTo {
			parts = append(parts, fmt.Sprintf("(%d)", plan.YearFrom))
		} else {
			parts = append(parts, fmt.Sprintf("(%d–%d)", plan.YearFrom, plan.YearTo))
		}
	}
	return strings.Join(parts, " ")
}

func formatPersonList(people []string, lang string) string {
	if len(people) == 0 {
		return ""
	}
	if len(people) == 1 {
		return people[0]
	}
	if lang == "en" {
		return strings.Join(people, " and ")
	}
	return strings.Join(people, " y ")
}

func formatTitleWithYear(m clients.MovieDetail) string {
	if m.Year != nil {
		return fmt.Sprintf("%s (%d)", m.Title, *m.Year)
	}
	return m.Title
}

func formatCompareStats(m clients.MovieDetail, lang string) string {
	var parts []string
	if len(m.Genres) > 0 {
		genres := translateGenres(limitSlice(m.Genres, 2), lang)
		if lang == "es" {
			parts = append(parts, strings.Join(genres, " y "))
		} else {
			parts = append(parts, strings.Join(genres, "/"))
		}
	}
	if len(m.Directors) > 0 && lang == "es" {
		parts = append(parts, "dir. "+m.Directors[0])
	}
	if m.IMDB.Rating != nil {
		parts = append(parts, fmt.Sprintf("IMDb %.1f", *m.IMDB.Rating))
	}
	if len(parts) == 0 {
		if lang == "en" {
			return "catalog entry"
		}
		return "ficha en catálogo"
	}
	return strings.Join(parts, ", ")
}

func intersectFold(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	setB := make(map[string]string, len(b))
	for _, x := range b {
		clean := strings.TrimSpace(x)
		if clean != "" {
			setB[strings.ToLower(clean)] = clean
		}
	}
	var out []string
	seen := make(map[string]struct{})
	for _, x := range a {
		clean := strings.TrimSpace(x)
		lx := strings.ToLower(clean)
		if _, ok := setB[lx]; ok {
			if _, dup := seen[lx]; !dup {
				seen[lx] = struct{}{}
				out = append(out, clean)
			}
		}
	}
	return out
}

func translateGenres(genres []string, lang string) []string {
	if lang != "es" {
		return genres
	}
	out := make([]string, len(genres))
	for i, g := range genres {
		if es, ok := genreLabelsES[g]; ok {
			out[i] = es
		} else {
			out[i] = g
		}
	}
	return out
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
	b.WriteString(formatTitleWithYear(m))

	var meta []string
	if len(m.Directors) > 0 {
		if lang == "en" {
			meta = append(meta, "directed by "+m.Directors[0])
		} else {
			meta = append(meta, "dirigida por "+m.Directors[0])
		}
	}
	if len(m.Genres) > 0 {
		genres := translateGenres(limitSlice(m.Genres, 2), lang)
		if lang == "es" {
			meta = append(meta, strings.Join(genres, " y "))
		} else {
			meta = append(meta, strings.Join(genres, "/"))
		}
	}
	if m.IMDB.Rating != nil {
		meta = append(meta, fmt.Sprintf("IMDb %.1f", *m.IMDB.Rating))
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
		if len([]rune(title)) >= 2 && mentionsTitle(lowerReply, title) {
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
