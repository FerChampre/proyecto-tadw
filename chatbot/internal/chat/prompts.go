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
	Titles        []string `json:"titles"`
	SearchQueryEN string   `json:"search_query_en"`
	Genre         string   `json:"genre"`
	YearFrom      int      `json:"year_from"`
	YearTo        int      `json:"year_to"`
	UseUserRecs   bool     `json:"use_user_recs"`
}

var intentJSONSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "intent": {"type": "string", "enum": ["search", "recommend", "similar", "details", "compare", "off_topic"]},
    "titles": {"type": "array", "items": {"type": "string"}},
    "search_query_en": {"type": "string"},
    "genre": {"type": "string"},
    "year_from": {"type": "integer"},
    "year_to": {"type": "integer"},
    "use_user_recs": {"type": "boolean"}
  },
  "required": ["intent", "titles", "search_query_en", "genre", "year_from", "year_to", "use_user_recs"],
  "additionalProperties": false
}`)

var answerJSONSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "reply": {"type": "string"},
    "movie_ids": {"type": "array", "items": {"type": "string"}}
  },
  "required": ["reply", "movie_ids"],
  "additionalProperties": false
}`)

const intentSystemPrompt = `You extract structured movie search intent for DCIC-Flix26 (an English movie catalog).
Rules:
- Set intent="off_topic" ONLY if the user asks about something unrelated to movies, series, actors, directors, genres, or cinema recommendations (e.g. programming code, recipes, math, weather).
- Otherwise set intent to one of: "search", "recommend", "similar", "details", "compare".
- titles: exact MOVIE TITLES ONLY explicitly named by the user (e.g. "Inception", "Interstellar"). NEVER put director names, actor names, or generic words in titles — put directors and actors in search_query_en instead.
- search_query_en: concise English keywords describing themes, plot motifs, tone, directors, or actors (e.g. "christopher nolan", "space time travel", "star wars").
- genre: one canonical English IMDb genre from [Action, Adventure, Animation, Biography, Comedy, Crime, Documentary, Drama, Family, Fantasy, Film-Noir, History, Horror, Music, Musical, Mystery, News, Reality-TV, Romance, Sci-Fi, Short, Sport, Talk-Show, Thriller, War, Western], or "" if none.
- year_from / year_to: 4-digit start/end years (e.g. 90s -> 1990..1999), or 0 when unspecified.
- use_user_recs: true when the user wants personalized picks.`

func generationSystemPrompt(lang, catalogContext string) string {
	langInstruction := "Respond strictly in natural English."
	if lang == "es" {
		langInstruction = "Respond strictly in natural Spanish (rioplatense or neutral Spanish). NEVER leave English sentences or copy raw English plot descriptions: translate and paraphrase everything into Spanish."
	}
	return fmt.Sprintf(`You are DCIC-Flix26's friendly, knowledgeable cinephile assistant. %s
STYLE & GROUNDING RULES:
1. Be genuinely conversational: write 2 to 4 natural sentences explaining WHY the suggested film(s) match what the user is looking for, citing concrete details from [CATALOG CONTEXT] (year, director, IMDb score, or a brief plot hook), and close with a short follow-up question to keep the conversation going.
2. NEVER answer with only a bare movie title, a dry list, or a one-word yes/no. If multiple strong matches exist in [CATALOG CONTEXT] (e.g. up to 3 films by a requested director or saga), highlight 2 or 3 of them naturally.
3. Use ONLY facts and titles present in [CATALOG CONTEXT]. Never invent movies, directors, plots, ratings, or IDs.
4. Return valid JSON with keys "reply" (your conversational answer) and "movie_ids" (array of exact bracketed IDs from [CATALOG CONTEXT] whose titles you discuss in "reply"). Every ID in "movie_ids" MUST match the exact title you wrote about.
5. If [CATALOG CONTEXT] does not have an exact match to what was asked, say so transparently while briefly commenting on the closest matches present in [CATALOG CONTEXT] if relevant.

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
		cast := strings.Join(limitSlice(m.Cast, 4), ", ")
		if cast == "" {
			cast = "N/A"
		}
		plot := strings.TrimSpace(m.Plot)
		if plot == "" && m.Fullplot != nil {
			plot = strings.TrimSpace(*m.Fullplot)
		}
		plot = truncateRunes(strings.Join(strings.Fields(plot), " "), 220)
		fmt.Fprintf(&b, "[%s] %s (%s) | Genres: %s | IMDb: %s | Dir: %s | Cast: %s | Plot: %s",
			m.ID, m.Title, yearStr, genres, ratingStr, directors, cast, plot)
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
