package chat

import (
	"encoding/json"
	"fmt"
	"strings"

	"dcic-flix26/chatbot/internal/clients"
)

// IntentExtraction estructura la intención y filtros extraídos de una consulta cinéfila.
type IntentExtraction struct {
	Intent        string   `json:"intent"`
	People        []string `json:"people"`
	Titles        []string `json:"titles"`
	Genre         string   `json:"genre"`
	YearFrom      int      `json:"year_from"`
	YearTo        int      `json:"year_to"`
	SearchQueryEN string   `json:"search_query_en"`
	UseUserRecs   bool     `json:"use_user_recs"`
}

var intentJSONSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "intent": {"type": "string", "enum": ["search", "recommend", "similar", "details", "compare", "off_topic"]},
    "people": {"type": "array", "items": {"type": "string"}, "maxItems": 3},
    "titles": {"type": "array", "items": {"type": "string"}, "maxItems": 3},
    "genre": {"type": "string", "maxLength": 24},
    "year_from": {"type": "integer"},
    "year_to": {"type": "integer"},
    "search_query_en": {"type": "string", "maxLength": 64},
    "use_user_recs": {"type": "boolean"}
  },
  "required": ["intent", "people", "titles", "genre", "year_from", "year_to", "search_query_en", "use_user_recs"],
  "additionalProperties": false
}`)

var answerJSONSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "movie_indices": {"type": "array", "items": {"type": "integer"}, "maxItems": 3},
    "reply": {"type": "string"}
  },
  "required": ["movie_indices", "reply"],
  "additionalProperties": false
}`)

const intentSystemPrompt = `Extract structured movie search intent for an English catalog.
Rules:
- Resolve follow-ups using recent history if present.
- intent="off_topic" ONLY when unrelated to cinema, films, actors, directors, or recommendations (e.g. code, math, recipes, weather).
- Otherwise intent is one of: "search", "recommend", "similar", "details", "compare".
- people: ONLY actor or director names actually mentioned by the user (otherwise []).
- titles: ONLY exact movie titles explicitly named by the user (otherwise []; put people in people, never in titles).
- genre: one canonical English genre from [Action, Adventure, Animation, Biography, Comedy, Crime, Documentary, Drama, Family, Fantasy, Film-Noir, History, Horror, Music, Musical, Mystery, News, Romance, Sci-Fi, Short, Sport, Talk-Show, Thriller, War, Western], or "" if none mentioned.
- year_from / year_to: 4-digit year range if mentioned, else 0.
- search_query_en: concise English plot/theme/franchise keywords (excluding genre and years), or "" if none.
- use_user_recs: true when requesting personalized picks.`

func generationSystemPrompt(lang, catalogContext string) string {
	langInstruction := "Respond strictly in natural English."
	if lang == "es" {
		langInstruction = "Respond strictly in natural Spanish (rioplatense or neutral Spanish). NEVER leave English sentences or copy raw English plot descriptions: translate and paraphrase everything into Spanish."
	}
	return fmt.Sprintf(`You are DCIC-Flix26's friendly, knowledgeable cinephile assistant. %s
STYLE & GROUNDING RULES:
1. Return valid JSON with keys "movie_indices" (array of 1-based integers from [CATALOG CONTEXT] whose titles you discuss in "reply", e.g. [1, 2]) FIRST, and "reply" (your conversational answer) SECOND.
2. Write 2 to 3 concise sentences (under 65 words total), always ending with proper punctuation, explaining WHY the suggested film(s) match what the user wants using concrete details from [CATALOG CONTEXT], and close with a brief follow-up question.
3. NEVER answer with only a bare movie title, a dry list, or a one-word yes/no. If multiple strong matches exist in [CATALOG CONTEXT], highlight 2 or 3 of them naturally.
4. STRICT GROUNDING: Use ONLY movies, titles, years, directors, actors, ratings, and facts present in [CATALOG CONTEXT]. NEVER invent titles, years, or details outside [CATALOG CONTEXT]. Every index in "movie_indices" MUST correspond to a movie you discuss in "reply".
5. If [CATALOG CONTEXT] does not have an exact match to what was asked, explain transparently which related options ARE present in [CATALOG CONTEXT].

[CATALOG CONTEXT]
%s`, langInstruction, catalogContext)
}

func buildCatalogContext(movies []clients.MovieDetail) string {
	var b strings.Builder
	for i, m := range movies {
		if i > 0 {
			b.WriteByte('\n')
		}
		yearStr := "N/A"
		if m.Year != nil {
			yearStr = fmt.Sprintf("%d", *m.Year)
		}
		ratingStr := "N/A"
		if m.IMDB.Rating != nil {
			ratingStr = fmt.Sprintf("%.1f", *m.IMDB.Rating)
		}
		genres := strings.Join(limitSlice(m.Genres, 3), ", ")
		if genres == "" {
			genres = "N/A"
		}
		directors := strings.Join(limitSlice(m.Directors, 2), ", ")
		if directors == "" {
			directors = "N/A"
		}
		cast := strings.Join(limitSlice(m.Cast, 2), ", ")
		if cast == "" {
			cast = "N/A"
		}
		plot := strings.TrimSpace(m.Plot)
		if plot == "" && m.Fullplot != nil {
			plot = strings.TrimSpace(*m.Fullplot)
		}
		plot = truncateRunes(strings.Join(strings.Fields(plot), " "), 100)
		fmt.Fprintf(&b, "[%d] %s (%s) | Genres: %s | IMDb: %s | Dir: %s | Cast: %s | Plot: %s",
			i+1, m.Title, yearStr, genres, ratingStr, directors, cast, plot)
	}
	return b.String()
}

func limitSlice(items []string, max int) []string {
	if len(items) <= max {
		return items
	}
	return items[:max]
}

func truncateRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	if limit <= 3 {
		return string(runes[:limit])
	}
	return strings.TrimSpace(string(runes[:limit-3])) + "..."
}

func offTopicReply(lang string) string {
	if lang == "en" {
		return "I'm the DCIC-Flix26 movie assistant! I can only help with films in our catalog, genres, directors, or personalized recommendations. What kind of movie are you in the mood for?"
	}
	return "¡Soy el asistente cinéfilo de DCIC-Flix26! Solo puedo ayudarte con películas de nuestro catálogo, géneros, directores o recomendaciones personalizadas. ¿Qué tipo de película tenés ganas de ver?"
}

func noResultsReply(lang string) string {
	if lang == "en" {
		return "I couldn't find any matching movies in the DCIC-Flix26 catalog for that request. Try describing a different genre, decade, or title."
	}
	return "No encontré películas en el catálogo de DCIC-Flix26 que coincidan con tu búsqueda. Probá describiendo otro género, década o título."
}
