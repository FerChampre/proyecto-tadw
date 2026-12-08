package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"dcic-flix26/chatbot/internal/clients"
)

type fakeCatalog struct {
	listCalls atomic.Int32
	byID      map[string]clients.MovieDetail
	err       error
}

func (f *fakeCatalog) ListMovies(_ context.Context, query, genre string, _ int) ([]clients.MovieSummary, error) {
	f.listCalls.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	var out []clients.MovieSummary
	for _, m := range f.byID {
		if query != "" && strings.Contains(strings.ToLower(m.Title), strings.ToLower(query)) {
			out = append(out, m.ToSummary())
		} else if query == "" && genre != "" {
			for _, g := range m.Genres {
				if strings.EqualFold(g, genre) {
					out = append(out, m.ToSummary())
					break
				}
			}
		}
	}
	return out, nil
}

func (f *fakeCatalog) GetMovie(_ context.Context, movieID string) (*clients.MovieDetail, error) {
	if f.err != nil {
		return nil, f.err
	}
	d, ok := f.byID[movieID]
	if !ok {
		return nil, clients.ErrNotFound
	}
	return &d, nil
}

func (f *fakeCatalog) GetMoviesByIDs(_ context.Context, ids []string) (map[string]clients.MovieDetail, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[string]clients.MovieDetail, len(ids))
	for _, id := range ids {
		if d, ok := f.byID[id]; ok {
			out[id] = d
		}
	}
	return out, nil
}

type fakeRecommender struct {
	mu            sync.Mutex
	searchCalls   atomic.Int32
	userRecCalls  atomic.Int32
	simCalls      atomic.Int32
	searchFn      func(p clients.SearchParams) ([]clients.ScoredMovie, error)
	searchHits    []clients.ScoredMovie
	userRecs      []clients.ScoredMovie
	simHits       []clients.ScoredMovie
	lastSearch    clients.SearchParams
	searchHistory []clients.SearchParams
	lastUserRecID string
	err           error
}

func (f *fakeRecommender) Search(_ context.Context, p clients.SearchParams) ([]clients.ScoredMovie, error) {
	f.searchCalls.Add(1)
	f.mu.Lock()
	f.lastSearch = p
	f.searchHistory = append(f.searchHistory, p)
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	if f.searchFn != nil {
		return f.searchFn(p)
	}
	return f.searchHits, nil
}

func (f *fakeRecommender) GetUserRecommendations(_ context.Context, userID string, _ int) ([]clients.ScoredMovie, error) {
	f.userRecCalls.Add(1)
	f.mu.Lock()
	f.lastUserRecID = userID
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.userRecs, nil
}

func (f *fakeRecommender) GetSimilarMovies(_ context.Context, _ string, _ int) ([]clients.ScoredMovie, error) {
	f.simCalls.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	return f.simHits, nil
}

type fakeLLM struct {
	calls atomic.Int32
	reqs  []clients.ChatRequest
	fn    func(call int, req clients.ChatRequest) (clients.ChatResponse, error)
}

func (f *fakeLLM) Chat(_ context.Context, req clients.ChatRequest) (clients.ChatResponse, error) {
	n := int(f.calls.Add(1))
	f.reqs = append(f.reqs, req)
	return f.fn(n, req)
}

func sampleCatalog() map[string]clients.MovieDetail {
	y1, y2, y3 := 1999, 1997, 2010
	r1, r2, r3 := 8.7, 7.6, 8.8
	out := map[string]clients.MovieDetail{
		"507f1f77bcf86cd799439001": {ID: "507f1f77bcf86cd799439001", Title: "The Matrix", Year: &y1, Genres: []string{"Sci-Fi", "Action"}, Directors: []string{"Lana Wachowski"}, Plot: strings.Repeat("Dream simulation hackers. ", 20), IMDB: clients.MovieDetailIMDB{Rating: &r1}},
		"507f1f77bcf86cd799439002": {ID: "507f1f77bcf86cd799439002", Title: "Event Horizon", Year: &y2, Genres: []string{"Sci-Fi", "Horror"}, Directors: []string{"Paul W. S. Anderson"}, Plot: "Rescue crew finds lost spaceship.", IMDB: clients.MovieDetailIMDB{Rating: &r2}},
		"507f1f77bcf86cd799439003": {ID: "507f1f77bcf86cd799439003", Title: "Inception", Year: &y3, Genres: []string{"Sci-Fi", "Action"}, Directors: []string{"Christopher Nolan"}, Cast: []string{"Leonardo DiCaprio", "Michael Caine"}, Plot: "Thief enters shared dreams.", IMDB: clients.MovieDetailIMDB{Rating: &r3}},
	}
	return out
}

func TestTurnOffTopicSkipsRetrieval(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{}
	llm := &fakeLLM{fn: func(_ int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		return clients.ChatResponse{Content: `{"intent":"off_topic","people":[],"titles":[],"search_query_en":"","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{Message: "¿Cómo ordeno un slice en Go?", Lang: "es"})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if len(out.Movies) != 0 || out.Movies == nil || cat.listCalls.Load() != 0 || rec.searchCalls.Load() != 0 || llm.calls.Load() != 1 {
		t.Fatalf("off-topic should bypass retrieval and step 2, out=%+v cat=%d rec=%d llm=%d", out, cat.listCalls.Load(), rec.searchCalls.Load(), llm.calls.Load())
	}
}

func TestTurnFiltersHallucinatedIndicesAndIDs(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{searchHits: []clients.ScoredMovie{
		{MovieID: "507f1f77bcf86cd799439001", Score: 0.9},
		{MovieID: "507f1f77bcf86cd799439002", Score: 0.8},
	}}
	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{Content: `{"intent":"search","people":[],"titles":[],"search_query_en":"twist","genre":"Sci-Fi","year_from":1990,"year_to":1999,"use_user_recs":false}`}, nil
		}
		return clients.ChatResponse{
			Content:  `{"movie_indices":[1,99,1],"reply":"Te recomiendo The Matrix (1999), dirigida por Lana Wachowski y con un estilo cyberpunk atrapante en el catálogo. ¿Querés ver otra de esa década?"}`,
			Provider: "remote",
		}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{Message: "Ciencia ficción de los 90 con un giro inesperado", Lang: "es"})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if len(out.Movies) != 1 || out.Movies[0].ID != "507f1f77bcf86cd799439001" {
		t.Fatalf("hallucinated/duplicate indices leaked: %+v", out.Movies)
	}
}

func TestTurnHeuristicFallbackPlainTextAndHistoryWindowCap(t *testing.T) {
	catMap := sampleCatalog()
	for i := 4; i <= 11; i++ {
		id := fmt.Sprintf("507f1f77bcf86cd7994390%02d", i)
		y := 1995
		catMap[id] = clients.MovieDetail{ID: id, Title: fmt.Sprintf("Extra Movie %d", i), Year: &y, Genres: []string{"Sci-Fi"}}
	}
	cat := &fakeCatalog{byID: catMap}
	hits := []clients.ScoredMovie{
		{MovieID: "507f1f77bcf86cd799439001", Score: 0.9},
		{MovieID: "507f1f77bcf86cd799439002", Score: 0.85},
	}
	for i := 4; i <= 11; i++ {
		hits = append(hits, clients.ScoredMovie{MovieID: fmt.Sprintf("507f1f77bcf86cd7994390%02d", i), Score: 0.7})
	}
	rec := &fakeRecommender{searchHits: hits}

	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{Content: "not valid json"}, nil
		}
		return clients.ChatResponse{Content: "Probá mirando The Matrix (1999), es una excelente opción del catálogo para lo que buscás. ¿Querés otra parecida?"}, nil
	}}

	var history []clients.ChatMessage
	for i := 0; i < 10; i++ {
		history = append(history, clients.ChatMessage{Role: "user", Content: fmt.Sprintf("msg %d", i)})
	}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{
		Message: "Ciencia ficción de los 90",
		History: history,
		UserID:  "usr_0001",
		Lang:    "es",
	})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if len(out.Movies) != 1 || out.Movies[0].Title != "The Matrix" {
		t.Fatalf("expected title-mention fallback for The Matrix, got %+v", out.Movies)
	}
	if len(llm.reqs[0].Messages) != 3 {
		t.Fatalf("expected 2 history turns + 1 current in step 1 = 3, got %d", len(llm.reqs[0].Messages))
	}
	step2Req := llm.reqs[1]
	if len(step2Req.Messages) != 7 {
		t.Fatalf("expected 6 history turns + 1 current message = 7, got %d", len(step2Req.Messages))
	}
	if entries := regexp.MustCompile(`(?m)^\[\d+\] `).FindAllString(step2Req.System, -1); len(entries) > maxCatalogMovies {
		t.Fatalf("catalog context exceeded %d movies: got %d", maxCatalogMovies, len(entries))
	}
	if rec.lastSearch.Genre != "Sci-Fi" || rec.lastSearch.YearFrom == nil || *rec.lastSearch.YearFrom != 1990 {
		t.Fatalf("unexpected heuristic search params: %+v", rec.lastSearch)
	}
}

func TestTurnSimilarAndUserRecsAndStep2Error503(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{
		simHits:  []clients.ScoredMovie{{MovieID: "507f1f77bcf86cd799439001", Score: 0.95}},
		userRecs: []clients.ScoredMovie{{MovieID: "507f1f77bcf86cd799439002", Score: 0.85}},
	}
	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			b, _ := json.Marshal(IntentExtraction{Intent: "similar", Titles: []string{"Inception"}, UseUserRecs: true})
			return clients.ChatResponse{Content: string(b)}, nil
		}
		return clients.ChatResponse{}, clients.ErrDependencyUnavailable
	}}

	svc := New(cat, rec, llm, nil)
	_, err := svc.Turn(context.Background(), TurnInput{Message: "Algo parecido a Inception para mí", UserID: "usr_0001"})
	if !errors.Is(err, clients.ErrDependencyUnavailable) {
		t.Fatalf("expected ErrDependencyUnavailable, got %v", err)
	}
	if rec.simCalls.Load() != 1 || rec.userRecCalls.Load() != 1 {
		t.Fatalf("expected similar & userRecs calls, got sim=%d userRec=%d", rec.simCalls.Load(), rec.userRecCalls.Load())
	}
}

func TestHeuristicIgnoresOpeningQuestionWordsAndExtractsPeople(t *testing.T) {
	ext := ExtractHeuristic("Hay alguna pelicula de Star Wars en el catalogo?", false)
	if ext.Intent != "search" || len(ext.Titles) != 0 || ext.SearchQueryEN != "star wars" || ext.Genre != "" {
		t.Fatalf("unexpected Star Wars extraction: %+v", ext)
	}

	nolan := ExtractHeuristic("hay peliculas de Christopher Nolan?", false)
	if nolan.Intent != "search" || len(nolan.Titles) != 0 || nolan.SearchQueryEN != "christopher nolan" || len(nolan.People) != 1 || nolan.People[0] != "Christopher Nolan" {
		t.Fatalf("unexpected Nolan extraction: %+v", nolan)
	}

	stallone := ExtractHeuristic("hay peliculas con Stallone?", false)
	if len(stallone.People) != 1 || stallone.People[0] != "Stallone" || len(stallone.Titles) != 0 {
		t.Fatalf("expected People=[Stallone] and no polluted Titles, got %+v", stallone)
	}

	lowStallone := ExtractHeuristic("hay peliculas con stallone", false)
	if len(lowStallone.People) != 1 || lowStallone.People[0] != "stallone" {
		t.Fatalf("expected lowercase People=[stallone], got %+v", lowStallone)
	}

	dicaprio := ExtractHeuristic("algo donde actúe DiCaprio", false)
	if len(dicaprio.People) != 1 || dicaprio.People[0] != "DiCaprio" {
		t.Fatalf("expected People=[DiCaprio], got %+v", dicaprio)
	}

	tarantino := ExtractHeuristic("que tenes de Tarantino?", false)
	if len(tarantino.People) != 1 || tarantino.People[0] != "Tarantino" {
		t.Fatalf("expected People=[Tarantino], got %+v", tarantino)
	}

	scifi90s := ExtractHeuristic("Recomiéndame una película de ciencia ficción de los años 90 con un giro inesperado", false)
	if scifi90s.Genre != "Sci-Fi" || scifi90s.YearFrom != 1990 || scifi90s.YearTo != 1999 || len(scifi90s.People) != 0 || len(scifi90s.Titles) != 0 {
		t.Fatalf("unexpected 90s sci-fi heuristic: %+v", scifi90s)
	}
	if strings.Contains(scifi90s.SearchQueryEN, "ciencia") || strings.Contains(scifi90s.SearchQueryEN, "90") {
		t.Fatalf("Spanish genre/decade leaked into SearchQueryEN: %q", scifi90s.SearchQueryEN)
	}
}

func TestLocalStep1CorruptedDirectorDoesNotPolluteWithWinniePooh(t *testing.T) {
	yNolan, rNolan := 2010, 8.8
	inception := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439088",
		Title:     "Inception",
		Year:      &yNolan,
		Genres:    []string{"Action", "Sci-Fi"},
		Directors: []string{"Christopher Nolan"},
		Plot:      "A thief steals secrets through dream-sharing technology.",
		IMDB:      clients.MovieDetailIMDB{Rating: &rNolan},
	}
	pooh := clients.MovieDetail{
		ID:    "507f1f77bcf86cd799439099",
		Title: "Pooh's Grand Adventure: The Search for Christopher Robin",
		Plot:  "Winnie the Pooh and Christopher Robin are best friends forever.",
	}
	cat := &fakeCatalog{byID: map[string]clients.MovieDetail{inception.ID: inception, pooh.ID: pooh}}
	rec := &fakeRecommender{searchHits: []clients.ScoredMovie{{MovieID: inception.ID, Score: 0.92}}}

	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{
				Content:  `{"intent":"search","people":[],"titles":["Christopher"],"search_query_en":"christopher","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`,
				Provider: "local",
			}, nil
		}
		return clients.ChatResponse{
			Content:  `{"movie_indices":[1],"reply":"Inception (2010)"}`,
			Provider: "local",
		}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{Message: "hay peliculas de Christopher Nolan?", Lang: "es"})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if rec.lastSearch.Query != "christopher nolan" {
		t.Fatalf("expected recommender query 'christopher nolan', got %q", rec.lastSearch.Query)
	}
	if len(out.Movies) != 1 || out.Movies[0].ID != inception.ID {
		t.Fatalf("expected Inception, got %+v", out.Movies)
	}
	if strings.Contains(out.Reply, "dream-sharing") || !strings.Contains(out.Reply, "Acción y Ciencia ficción") {
		t.Fatalf("Spanish fallback leaked English plot or skipped translated genres: %q", out.Reply)
	}
}

func TestConversationalSafeguardOnBareOrMismatchedSmallModelReply(t *testing.T) {
	year := 2007
	rating := 8.2
	robotChicken := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439055",
		Title:     "Robot Chicken: Star Wars",
		Year:      &year,
		Genres:    []string{"Animation", "Comedy"},
		Directors: []string{"Seth Green"},
		Plot:      "A stop-motion parody of Star Wars scenes with quirky sketches.",
		IMDB:      clients.MovieDetailIMDB{Rating: &rating},
	}
	cat := &fakeCatalog{byID: map[string]clients.MovieDetail{robotChicken.ID: robotChicken}}
	rec := &fakeRecommender{searchHits: []clients.ScoredMovie{{MovieID: robotChicken.ID, Score: 0.9}}}

	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{Content: `{"intent":"search","people":[],"titles":["Star Wars"],"search_query_en":"star wars","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`}, nil
		}
		return clients.ChatResponse{
			Content:  `{"movie_indices":[1],"reply":"Star Wars: Episode I - The Phantom Menace (1999)"}`,
			Provider: "local",
		}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{Message: "Hay alguna pelicula de Star Wars en el catalogo?", Lang: "es"})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if strings.Contains(out.Reply, "Phantom Menace") {
		t.Fatalf("mismatched title leaked into final reply: %q", out.Reply)
	}
	if !strings.Contains(out.Reply, "Robot Chicken: Star Wars") || !strings.Contains(out.Reply, "Seth Green") {
		t.Fatalf("expected enriched conversational reply with real movie details, got %q", out.Reply)
	}
	if len(out.Movies) != 1 || out.Movies[0].ID != robotChicken.ID {
		t.Fatalf("unexpected movies: %+v", out.Movies)
	}
}

func TestSpanishAssignmentExample1_90sSciFiTwistRelaxationAndAntiHallucination(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{
		searchFn: func(p clients.SearchParams) ([]clients.ScoredMovie, error) {
			if p.Query != "" {
				return nil, nil
			}
			if p.Genre == "Sci-Fi" && p.YearFrom != nil && *p.YearFrom == 1990 && p.YearTo != nil && *p.YearTo == 1999 {
				return []clients.ScoredMovie{
					{MovieID: "507f1f77bcf86cd799439001", Score: 0.91},
					{MovieID: "507f1f77bcf86cd799439002", Score: 0.78},
				}, nil
			}
			return nil, nil
		},
	}

	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{
				Content:  `{"intent":"search","people":[],"titles":[],"search_query_en":"twist surprise","genre":"Sci-Fi","year_from":1990,"year_to":1999,"use_user_recs":false}`,
				Provider: "local",
			}, nil
		}
		return clients.ChatResponse{
			Content:  `{"movie_indices":[],"reply":"Te recomiendo The Sixth Sense (1999), tiene uno de los mejores giros inesperados de los años 90."}`,
			Provider: "local",
		}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{
		Message: "Recomiéndame una película de ciencia ficción de los años 90 con un giro inesperado",
		Lang:    "es",
	})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if len(rec.searchHistory) != 2 || rec.searchHistory[1].Query != "" || rec.searchHistory[1].Genre != "Sci-Fi" || *rec.searchHistory[1].YearFrom != 1990 {
		t.Fatalf("expected progressive filter-only relaxation keeping 90s Sci-Fi, got %+v", rec.searchHistory)
	}
	if strings.Contains(out.Reply, "Sixth Sense") {
		t.Fatalf("hallucinated title leaked into reply: %q", out.Reply)
	}
	if len(out.Movies) != 2 || out.Movies[0].Title != "The Matrix" || out.Movies[1].Title != "Event Horizon" {
		t.Fatalf("expected grounded 90s Sci-Fi movies, got %+v", out.Movies)
	}
	if !strings.Contains(out.Reply, "The Matrix") || !strings.Contains(out.Reply, "Ciencia ficción") {
		t.Fatalf("expected Spanish grounded reply mentioning catalog films, got %q", out.Reply)
	}
}

func TestSpanishAssignmentExample2_CompareInceptionAndInterstellar(t *testing.T) {
	yInc, rInc := 2010, 8.8
	yInt, rInt := 2014, 8.7
	inception := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439003",
		Title:     "Inception",
		Year:      &yInc,
		Genres:    []string{"Action", "Adventure", "Sci-Fi"},
		Directors: []string{"Christopher Nolan"},
		Cast:      []string{"Leonardo DiCaprio", "Michael Caine"},
		IMDB:      clients.MovieDetailIMDB{Rating: &rInc},
	}
	interstellar := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439004",
		Title:     "Interstellar",
		Year:      &yInt,
		Genres:    []string{"Adventure", "Drama", "Sci-Fi"},
		Directors: []string{"Christopher Nolan"},
		Cast:      []string{"Matthew McConaughey", "Michael Caine"},
		IMDB:      clients.MovieDetailIMDB{Rating: &rInt},
	}
	cat := &fakeCatalog{byID: map[string]clients.MovieDetail{
		inception.ID:    inception,
		interstellar.ID: interstellar,
	}}
	rec := &fakeRecommender{}
	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{
				Content:  `{"intent":"compare","people":[],"titles":["Inception","Interstellar"],"search_query_en":"inception interstellar","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`,
				Provider: "local",
			}, nil
		}
		return clients.ChatResponse{
			Content:  `{"movie_indices":[1],"reply":"Inception (2010) trata sobre sueños y es de Christopher Nolan, muy buena opción para ver."}`,
			Provider: "local",
		}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{
		Message: "¿Qué tienen en común Inception e Interstellar?",
		Lang:    "es",
	})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if len(out.Movies) != 2 {
		t.Fatalf("expected both compared movies, got %+v", out.Movies)
	}
	if !strings.Contains(out.Reply, "Inception") || !strings.Contains(out.Reply, "Interstellar") || !strings.Contains(out.Reply, "Christopher Nolan") {
		t.Fatalf("expected grounded comparison mentioning both movies and Christopher Nolan, got %q", out.Reply)
	}
}

func TestNaturalActorQueryWithMisclassifiedTitleFallsBackToRecommenderAndPostFilters(t *testing.T) {
	yRocky, rRocky := 1979, 7.1
	yNoise, rNoise := 2005, 5.2
	rocky := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439011",
		Title:     "Rocky II",
		Year:      &yRocky,
		Genres:    []string{"Drama", "Sport"},
		Directors: []string{"Sylvester Stallone"},
		Cast:      []string{"Sylvester Stallone", "Talia Shire"},
		IMDB:      clients.MovieDetailIMDB{Rating: &rRocky},
	}
	noise := clients.MovieDetail{
		ID:     "507f1f77bcf86cd799439012",
		Title:  "Unrelated Action",
		Year:   &yNoise,
		Genres: []string{"Action"},
		Cast:   []string{"Someone Else"},
		IMDB:   clients.MovieDetailIMDB{Rating: &rNoise},
	}
	cat := &fakeCatalog{byID: map[string]clients.MovieDetail{rocky.ID: rocky, noise.ID: noise}}
	rec := &fakeRecommender{searchHits: []clients.ScoredMovie{
		{MovieID: noise.ID, Score: 0.95},
		{MovieID: rocky.ID, Score: 0.85},
	}}
	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{
				Content:  `{"intent":"search","people":[],"titles":["Stallone"],"search_query_en":"","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`,
				Provider: "local",
			}, nil
		}
		return clients.ChatResponse{
			Content:  `{"movie_indices":[1],"reply":"Sí, en el catálogo podés ver Rocky II (1979), dirigida y protagonizada por Sylvester Stallone con un sólido IMDb 7.1. ¿Querés buscar otra entrega de la saga?"}`,
			Provider: "local",
		}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{Message: "hay peliculas con Stallone?", Lang: "es"})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if len(out.Movies) != 1 || out.Movies[0].ID != rocky.ID {
		t.Fatalf("expected post-retrieval filtering to keep only Rocky II, got %+v", out.Movies)
	}
}

func TestVerifierRejectsHallucinatedYearsDenialsAndEnglishLeaks(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{searchHits: []clients.ScoredMovie{{MovieID: "507f1f77bcf86cd799439001", Score: 0.9}}}

	cases := []struct {
		name      string
		step2Resp string
		mustNot   string
		mustHave  string
	}{
		{
			name:      "hallucinated year mixed with valid title",
			step2Resp: `{"movie_indices":[1],"reply":"Te recomiendo The Matrix (1999) y también podrías ver otro clásico del año (1982) en el catálogo."}`,
			mustNot:   "1982",
			mustHave:  "The Matrix",
		},
		{
			name:      "false negative denial despite retrieved hits",
			step2Resp: `{"movie_indices":[1],"reply":"Lo siento, no encontré ninguna película relacionada con The Matrix en nuestro catálogo por ahora."}`,
			mustNot:   "no encontré",
			mustHave:  "The Matrix",
		},
		{
			name:      "english language leak on spanish prompt",
			step2Resp: `{"movie_indices":[1],"reply":"Here is The Matrix from the catalog, a movie with great action and a mind-bending story about reality and dreams."}`,
			mustNot:   "mind-bending",
			mustHave:  "The Matrix",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
				if call == 1 {
					return clients.ChatResponse{Content: `{"intent":"search","people":[],"titles":[],"search_query_en":"matrix","genre":"Sci-Fi","year_from":1990,"year_to":1999,"use_user_recs":false}`}, nil
				}
				return clients.ChatResponse{Content: tc.step2Resp, Provider: "local"}, nil
			}}
			svc := New(cat, rec, llm, nil)
			out, err := svc.Turn(context.Background(), TurnInput{Message: "peliculas sci-fi de los 90", Lang: "es"})
			if err != nil {
				t.Fatalf("Turn err=%v", err)
			}
			if strings.Contains(out.Reply, tc.mustNot) || !strings.Contains(out.Reply, tc.mustHave) {
				t.Fatalf("case %s failed: reply=%q", tc.name, out.Reply)
			}
		})
	}
}

func TestOpenEndedAnonymousRecommendationCallsPopularFallback(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{userRecs: []clients.ScoredMovie{
		{MovieID: "507f1f77bcf86cd799439003", Score: 0.95},
		{MovieID: "507f1f77bcf86cd799439001", Score: 0.90},
	}}
	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{Content: `{"intent":"recommend","people":[],"titles":[],"search_query_en":"","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`}, nil
		}
		return clients.ChatResponse{Content: `{"movie_indices":[1,2],"reply":"Para hoy te sugiero Inception (2010) y The Matrix (1999), dos opciones imperdibles del catálogo. ¿Qué género preferís?"}`}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{Message: "¿qué me recomendás ver hoy?", Lang: "es"})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if rec.lastUserRecID != "__popular__" {
		t.Fatalf("expected anonymous recommend to call __popular__, got %q", rec.lastUserRecID)
	}
	if len(out.Movies) != 2 {
		t.Fatalf("expected 2 recommended movies, got %+v", out.Movies)
	}
}

func TestLocalHallucinatedGenreAndYearAreStripped(t *testing.T) {
	yTar, rTar := 1994, 8.9
	yRocky, rRocky := 1979, 7.1
	pulp := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439021",
		Title:     "Pulp Fiction",
		Year:      &yTar,
		Genres:    []string{"Crime", "Drama"},
		Directors: []string{"Quentin Tarantino"},
		IMDB:      clients.MovieDetailIMDB{Rating: &rTar},
	}
	rocky := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439022",
		Title:     "Rocky II",
		Year:      &yRocky,
		Genres:    []string{"Drama", "Sport"},
		Directors: []string{"Sylvester Stallone"},
		Cast:      []string{"Sylvester Stallone"},
		IMDB:      clients.MovieDetailIMDB{Rating: &rRocky},
	}
	cat := &fakeCatalog{byID: map[string]clients.MovieDetail{pulp.ID: pulp, rocky.ID: rocky}}

	t.Run("strips unrequested genre on Tarantino query", func(t *testing.T) {
		rec := &fakeRecommender{searchHits: []clients.ScoredMovie{{MovieID: pulp.ID, Score: 0.95}}}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{
					Content:  `{"intent":"search","people":["Quentin Tarantino"],"titles":[],"genre":"Comedy","year_from":0,"year_to":0,"search_query_en":"quentin tarantino","use_user_recs":false}`,
					Provider: "local",
				}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1],"reply":"Sí, tenemos Pulp Fiction (1994), dirigida por Quentin Tarantino con un IMDb de 8.9. ¿Querés ver otra obra suya?"}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "que tenes de Tarantino?", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if rec.lastSearch.Genre != "" {
			t.Fatalf("expected hallucinated genre to be cleared, got %q", rec.lastSearch.Genre)
		}
		if len(out.Movies) != 1 || out.Movies[0].Title != "Pulp Fiction" {
			t.Fatalf("expected Pulp Fiction, got %+v", out.Movies)
		}
	})

	t.Run("strips unrequested year range on Stallone query", func(t *testing.T) {
		rec := &fakeRecommender{searchHits: []clients.ScoredMovie{{MovieID: rocky.ID, Score: 0.95}}}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{
					Content:  `{"intent":"search","people":["Sylvester Stallone"],"titles":[],"genre":"","year_from":2000,"year_to":2020,"search_query_en":"stallone","use_user_recs":false}`,
					Provider: "local",
				}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1],"reply":"Sí, tenemos Rocky II (1979) con Sylvester Stallone, ideal para disfrutar un clásico deportivo. ¿Buscás otra de la saga?"}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "hay peliculas con Stallone?", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if rec.lastSearch.YearFrom != nil || rec.lastSearch.YearTo != nil {
			t.Fatalf("expected hallucinated years to be cleared, got %+v", rec.lastSearch)
		}
		if len(out.Movies) != 1 || out.Movies[0].Title != "Rocky II" {
			t.Fatalf("expected Rocky II, got %+v", out.Movies)
		}
	})
}

func TestLocalOffTopicAndCompareGuardsAndCardParity(t *testing.T) {
	t.Run("intercepts off-topic even when local misclassifies as details", func(t *testing.T) {
		cat := &fakeCatalog{byID: sampleCatalog()}
		rec := &fakeRecommender{}
		llm := &fakeLLM{fn: func(_ int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			return clients.ChatResponse{
				Content:  `{"intent":"details","people":[],"titles":["Go"],"genre":"","year_from":0,"year_to":0,"search_query_en":"slice go","use_user_recs":false}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "¿Cómo ordeno un slice en Go?", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if len(out.Movies) != 0 || cat.listCalls.Load() != 0 || rec.searchCalls.Load() != 0 || llm.calls.Load() != 1 {
			t.Fatalf("expected off-topic guard to skip retrieval and step 2, out=%+v cat=%d rec=%d llm=%d", out, cat.listCalls.Load(), rec.searchCalls.Load(), llm.calls.Load())
		}
	})

	t.Run("upgrades downgraded similar to compare with both titles", func(t *testing.T) {
		yInc, rInc := 2010, 8.8
		yInt, rInt := 2014, 8.7
		inception := clients.MovieDetail{ID: "507f1f77bcf86cd799439003", Title: "Inception", Year: &yInc, Genres: []string{"Sci-Fi"}, Directors: []string{"Christopher Nolan"}, IMDB: clients.MovieDetailIMDB{Rating: &rInc}}
		interstellar := clients.MovieDetail{ID: "507f1f77bcf86cd799439004", Title: "Interstellar", Year: &yInt, Genres: []string{"Sci-Fi"}, Directors: []string{"Christopher Nolan"}, IMDB: clients.MovieDetailIMDB{Rating: &rInt}}
		cat := &fakeCatalog{byID: map[string]clients.MovieDetail{inception.ID: inception, interstellar.ID: interstellar}}
		rec := &fakeRecommender{}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{
					Content:  `{"intent":"similar","people":[],"titles":["Inception"],"genre":"","year_from":0,"year_to":0,"search_query_en":"inception interstellar","use_user_recs":false}`,
					Provider: "local",
				}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1],"reply":"Inception (2010) y otras películas similares están disponibles."}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "¿Qué tienen en común Inception e Interstellar?", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if len(out.Movies) != 2 || !strings.Contains(out.Reply, "Interstellar") {
			t.Fatalf("expected compare upgrade with both movies, got reply=%q movies=%+v", out.Reply, out.Movies)
		}
	})

	t.Run("merges mentioned retrieved movie omitted from movie_indices", func(t *testing.T) {
		cat := &fakeCatalog{byID: sampleCatalog()}
		rec := &fakeRecommender{searchHits: []clients.ScoredMovie{
			{MovieID: "507f1f77bcf86cd799439001", Score: 0.9},
			{MovieID: "507f1f77bcf86cd799439002", Score: 0.8},
		}}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{Content: `{"intent":"search","people":[],"titles":[],"genre":"Sci-Fi","year_from":1990,"year_to":1999,"search_query_en":"","use_user_recs":false}`}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1],"reply":"Te sugiero The Matrix (1999) y Event Horizon (1997), dos clásicos imperdibles de ciencia ficción de los noventa. ¿Cuál preferís ver?"}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "peliculas sci-fi de los 90", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if len(out.Movies) != 2 || out.Movies[0].Title != "The Matrix" || out.Movies[1].Title != "Event Horizon" {
			t.Fatalf("expected 1-to-1 card parity for both mentioned movies, got %+v", out.Movies)
		}
	})
}

func TestLocalHallucinatedPeopleTruncationAndGenreGuards(t *testing.T) {
	yTar, rTar := 1994, 8.9
	pulp := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439021",
		Title:     "Pulp Fiction",
		Year:      &yTar,
		Genres:    []string{"Crime", "Drama"},
		Directors: []string{"Quentin Tarantino"},
		IMDB:      clients.MovieDetailIMDB{Rating: &rTar},
	}

	t.Run("strips hallucinated prompt-example person on open recommendation", func(t *testing.T) {
		cat := &fakeCatalog{byID: sampleCatalog()}
		rec := &fakeRecommender{userRecs: []clients.ScoredMovie{
			{MovieID: "507f1f77bcf86cd799439003", Score: 0.95},
		}}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{
					Content:  `{"intent":"recommend","people":["Sylvester Stallone"],"titles":[],"genre":"","year_from":0,"year_to":0,"search_query_en":"","use_user_recs":false}`,
					Provider: "local",
				}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1],"reply":"Para hoy te recomiendo Inception (2010), una gran película del catálogo. ¿Te interesa verla?"}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "qué me recomendás ver hoy?", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if rec.lastUserRecID != "__popular__" {
			t.Fatalf("expected __popular__ fallback when hallucinated person stripped, got %q", rec.lastUserRecID)
		}
		if strings.Contains(out.Reply, "Stallone") {
			t.Fatalf("hallucinated Stallone leaked into reply: %q", out.Reply)
		}
	})

	t.Run("rejects mid-sentence truncated reply", func(t *testing.T) {
		cat := &fakeCatalog{byID: sampleCatalog()}
		rec := &fakeRecommender{searchHits: []clients.ScoredMovie{{MovieID: "507f1f77bcf86cd799439001", Score: 0.9}}}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{Content: `{"intent":"search","people":[],"titles":[],"genre":"Sci-Fi","year_from":1990,"year_to":1999,"search_query_en":"","use_user_recs":false}`}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1],"reply":"Te recomiendo The Matrix (1999), es una excelente película de ciencia ficción de los 9"}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "peliculas sci-fi de los 90", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if strings.HasSuffix(strings.TrimSpace(out.Reply), "los 9") {
			t.Fatalf("truncated reply was not rejected: %q", out.Reply)
		}
		if !strings.HasSuffix(strings.TrimSpace(out.Reply), "?") {
			t.Fatalf("expected complete grounded reply ending with question, got %q", out.Reply)
		}
	})

	t.Run("rejects hallucinated genre absent from retrieved Tarantino films", func(t *testing.T) {
		cat := &fakeCatalog{byID: map[string]clients.MovieDetail{pulp.ID: pulp}}
		rec := &fakeRecommender{searchHits: []clients.ScoredMovie{{MovieID: pulp.ID, Score: 0.95}}}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{
					Content:  `{"intent":"search","people":["Quentin Tarantino"],"titles":[],"genre":"","year_from":0,"year_to":0,"search_query_en":"quentin tarantino","use_user_recs":false}`,
					Provider: "local",
				}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1],"reply":"Quentin Tarantino destaca en ciencia ficción con Pulp Fiction (1994), un clásico imperdible. ¿Querés ver otra suya?"}`,
				Provider: "local",
			}, nil
		}}
		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "que tenes de Tarantino?", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if strings.Contains(strings.ToLower(out.Reply), "ciencia ficción") {
			t.Fatalf("hallucinated genre leaked into Tarantino reply: %q", out.Reply)
		}
		if !strings.Contains(out.Reply, "Pulp Fiction") {
			t.Fatalf("expected grounded Tarantino reply mentioning Pulp Fiction, got %q", out.Reply)
		}
	})
}

func TestZeroHitTopicTranslatesKeywordsAndSimilarStripsPeople(t *testing.T) {
	yPir, rPir := 2003, 8.1
	pirates := clients.MovieDetail{
		ID:        "507f1f77bcf86cd799439031",
		Title:     "Pirates of the Caribbean: The Curse of the Black Pearl",
		Year:      &yPir,
		Genres:    []string{"Action", "Adventure", "Fantasy"},
		Directors: []string{"Gore Verbinski"},
		IMDB:      clients.MovieDetailIMDB{Rating: &rPir},
	}

	t.Run("translates untranslated spanish topic on zero-hit search", func(t *testing.T) {
		cat := &fakeCatalog{byID: map[string]clients.MovieDetail{pirates.ID: pirates}}
		rec := &fakeRecommender{
			searchFn: func(p clients.SearchParams) ([]clients.ScoredMovie, error) {
				if strings.Contains(strings.ToLower(p.Query), "pirates") {
					return []clients.ScoredMovie{{MovieID: pirates.ID, Score: 0.9}}, nil
				}
				return nil, nil
			},
		}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			switch call {
			case 1:
				return clients.ChatResponse{Content: "timeout_fallback", Provider: "local"}, errors.New("timeout")
			case 2:
				return clients.ChatResponse{Content: "pirates", Provider: "remote"}, nil
			default:
				return clients.ChatResponse{
					Content:  `{"movie_indices":[1],"reply":"Sí, en el catálogo tenemos Pirates of the Caribbean: The Curse of the Black Pearl (2003), una gran aventura de piratas con IMDb 8.1. ¿Querés ver otra de aventuras?"}`,
					Provider: "remote",
				}, nil
			}
		}}

		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "peliculas o series de piratas?", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if len(out.Movies) != 1 || out.Movies[0].ID != pirates.ID {
			t.Fatalf("expected translated keyword fallback to find Pirates of the Caribbean, got %+v", out.Movies)
		}
	})

	t.Run("masculine parecido triggers similar and clears overlapping people", func(t *testing.T) {
		cat := &fakeCatalog{byID: sampleCatalog()}
		rec := &fakeRecommender{
			simHits: []clients.ScoredMovie{
				{MovieID: "507f1f77bcf86cd799439003", Score: 0.9},
				{MovieID: "507f1f77bcf86cd799439002", Score: 0.8},
			},
		}
		llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
			if call == 1 {
				return clients.ChatResponse{
					Content:  `{"intent":"search","people":["The Matrix"],"titles":[],"genre":"","year_from":0,"year_to":0,"search_query_en":"the matrix","use_user_recs":false}`,
					Provider: "local",
				}, nil
			}
			return clients.ChatResponse{
				Content:  `{"movie_indices":[1,2,3],"reply":"Si te gustó The Matrix (1999), podés ver Inception (2010) o Event Horizon (1997), dos grandes opciones de ciencia ficción del catálogo. ¿Preferís otra década?"}`,
				Provider: "local",
			}, nil
		}}

		svc := New(cat, rec, llm, nil)
		out, err := svc.Turn(context.Background(), TurnInput{Message: "algo parecido a The Matrix", Lang: "es"})
		if err != nil {
			t.Fatalf("Turn err=%v", err)
		}
		if rec.simCalls.Load() != 1 {
			t.Fatalf("expected GetSimilarMovies to be called once, got %d", rec.simCalls.Load())
		}
		if len(out.Movies) < 2 || out.Movies[1].Title != "Inception" {
			t.Fatalf("expected similar movies after The Matrix, got %+v", out.Movies)
		}
	})
}
