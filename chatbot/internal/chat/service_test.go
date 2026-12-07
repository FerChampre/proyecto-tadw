package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	searchCalls  atomic.Int32
	userRecCalls atomic.Int32
	simCalls     atomic.Int32
	searchHits   []clients.ScoredMovie
	userRecs     []clients.ScoredMovie
	simHits      []clients.ScoredMovie
	lastSearch   clients.SearchParams
	err          error
}

func (f *fakeRecommender) Search(_ context.Context, p clients.SearchParams) ([]clients.ScoredMovie, error) {
	f.searchCalls.Add(1)
	f.lastSearch = p
	if f.err != nil {
		return nil, f.err
	}
	return f.searchHits, nil
}

func (f *fakeRecommender) GetUserRecommendations(_ context.Context, _ string, _ int) ([]clients.ScoredMovie, error) {
	f.userRecCalls.Add(1)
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
		"507f1f77bcf86cd799439001": {ID: "507f1f77bcf86cd799439001", Title: "The Matrix", Year: &y1, Genres: []string{"Sci-Fi", "Action"}, Plot: strings.Repeat("Dream simulation hackers. ", 20), IMDB: clients.MovieDetailIMDB{Rating: &r1}},
		"507f1f77bcf86cd799439002": {ID: "507f1f77bcf86cd799439002", Title: "Event Horizon", Year: &y2, Genres: []string{"Sci-Fi", "Horror"}, Plot: "Rescue crew finds lost spaceship.", IMDB: clients.MovieDetailIMDB{Rating: &r2}},
		"507f1f77bcf86cd799439003": {ID: "507f1f77bcf86cd799439003", Title: "Inception", Year: &y3, Genres: []string{"Sci-Fi", "Action"}, Plot: "Thief enters shared dreams.", IMDB: clients.MovieDetailIMDB{Rating: &r3}},
	}
	return out
}

func TestTurnOffTopicSkipsRetrieval(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{}
	llm := &fakeLLM{fn: func(_ int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		return clients.ChatResponse{Content: `{"intent":"off_topic","titles":[],"search_query_en":"","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`}, nil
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

func TestTurnFiltersHallucinatedMovieIDs(t *testing.T) {
	cat := &fakeCatalog{byID: sampleCatalog()}
	rec := &fakeRecommender{searchHits: []clients.ScoredMovie{
		{MovieID: "507f1f77bcf86cd799439001", Score: 0.9},
		{MovieID: "507f1f77bcf86cd799439002", Score: 0.8},
	}}
	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{Content: `{"intent":"search","titles":[],"search_query_en":"twist","genre":"Sci-Fi","year_from":1990,"year_to":1999,"use_user_recs":false}`}, nil
		}
		// Incluye un ID alucinado que no estaba en el conjunto recuperado.
		return clients.ChatResponse{Content: `{"reply":"Te recomiendo The Matrix y Fake Movie.","movie_ids":["507f1f77bcf86cd799439001","deadbeef0000000000000099","507f1f77bcf86cd799439001"]}`, Provider: "remote"}, nil
	}}

	svc := New(cat, rec, llm, nil)
	out, err := svc.Turn(context.Background(), TurnInput{Message: "Ciencia ficción de los 90 con un giro inesperado", Lang: "es"})
	if err != nil {
		t.Fatalf("Turn err=%v", err)
	}
	if len(out.Movies) != 1 || out.Movies[0].ID != "507f1f77bcf86cd799439001" {
		t.Fatalf("hallucinated/duplicate IDs leaked: %+v", out.Movies)
	}
}

func TestTurnHeuristicFallbackPlainTextAndHistoryWindowCap(t *testing.T) {
	catMap := sampleCatalog()
	// Agregamos 10 películas en total para validar el límite máximo de 8 en contexto.
	for i := 4; i <= 11; i++ {
		id := fmt.Sprintf("507f1f77bcf86cd7994390%02d", i)
		catMap[id] = clients.MovieDetail{ID: id, Title: fmt.Sprintf("Extra Movie %d", i), Genres: []string{"Sci-Fi"}}
	}
	cat := &fakeCatalog{byID: catMap}
	hits := []clients.ScoredMovie{
		{MovieID: "507f1f77bcf86cd799439001", Score: 0.9},
		{MovieID: "507f1f77bcf86cd799439002", Score: 0.85},
		{MovieID: "507f1f77bcf86cd799439003", Score: 0.8},
	}
	for i := 4; i <= 11; i++ {
		hits = append(hits, clients.ScoredMovie{MovieID: fmt.Sprintf("507f1f77bcf86cd7994390%02d", i), Score: 0.7})
	}
	rec := &fakeRecommender{searchHits: hits}

	llm := &fakeLLM{fn: func(call int, _ clients.ChatRequest) (clients.ChatResponse, error) {
		if call == 1 {
			return clients.ChatResponse{Content: "not valid json"}, nil // dispara fallback heurístico
		}
		// Modelo chico devuelve texto plano citando Inception.
		return clients.ChatResponse{Content: "Probá mirando Inception, es excelente."}, nil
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
	if len(out.Movies) != 1 || out.Movies[0].Title != "Inception" {
		t.Fatalf("expected title-mention fallback for Inception, got %+v", out.Movies)
	}
	step2Req := llm.reqs[1]
	// 6 mensajes del historial + 1 turno actual = 7 mensajes.
	if len(step2Req.Messages) != 7 {
		t.Fatalf("expected 6 history turns + 1 current message = 7, got %d", len(step2Req.Messages))
	}
	if got := strings.Count(step2Req.System, "[507f1f77bcf86cd7994390"); got > 8 {
		t.Fatalf("catalog context exceeded 8 movies: got %d", got)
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

func TestHeuristicIgnoresOpeningQuestionWords(t *testing.T) {
	ext := ExtractHeuristic("Hay alguna pelicula de Star Wars en el catalogo?", false)
	if ext.Intent != "search" {
		t.Fatalf("expected intent=search, got %q (titles=%v)", ext.Intent, ext.Titles)
	}
	if len(ext.Titles) != 0 {
		t.Fatalf("expected person/topic query to use SearchQueryEN without catalog-title pollution, got titles=%v", ext.Titles)
	}
	if ext.SearchQueryEN != "star wars" {
		t.Fatalf("expected SearchQueryEN='star wars', got %q", ext.SearchQueryEN)
	}

	nolan := ExtractHeuristic("hay peliculas de Christopher Nolan?", false)
	if nolan.Intent != "search" || len(nolan.Titles) != 0 || nolan.SearchQueryEN != "christopher nolan" {
		t.Fatalf("unexpected Nolan extraction: %+v", nolan)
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
				Content:  `{"intent":"search","titles":["Christopher"],"search_query_en":"christopher","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`,
				Provider: "local",
			}, nil
		}
		return clients.ChatResponse{
			Content:  `{"reply":"Inception (2010)","movie_ids":["507f1f77bcf86cd799439088"]}`,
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
			return clients.ChatResponse{Content: `{"intent":"search","titles":["Star Wars"],"search_query_en":"star wars","genre":"","year_from":0,"year_to":0,"use_user_recs":false}`}, nil
		}
		// Simula respuesta pobre y desalineada del modelo chico local.
		return clients.ChatResponse{
			Content:  `{"reply":"Star Wars: Episode I - The Phantom Menace (1999)","movie_ids":["507f1f77bcf86cd799439055"]}`,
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
