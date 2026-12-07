package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"dcic-flix26/backend/internal/clients"
	"dcic-flix26/backend/internal/users"
)

const (
	maxPreserveTerms = 20
	langCookieName   = "lang"
	defaultLangCode  = "en"
	spanishLangCode  = "es"
)

func resolveRequestLanguage(request *http.Request) string {
	cookie, err := request.Cookie(langCookieName)
	if err != nil {
		return defaultLangCode
	}
	if strings.TrimSpace(cookie.Value) == spanishLangCode {
		return spanishLangCode
	}
	return defaultLangCode
}

func (apiServer *server) serveMovieDetail(writer http.ResponseWriter, request *http.Request, movieID string) {
	writer.Header().Add("Vary", "Cookie")
	lang := resolveRequestLanguage(request)
	if !isValidHexID(movieID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{
			"field": "movie_id",
		})
		return
	}

	raw, err := apiServer.catalogClient.GetMovie(request.Context(), movieID)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}

	if !apiServer.shouldTranslate(lang) {
		writer.Header().Set("Content-Language", defaultLangCode)
		writeRawJSON(writer, http.StatusOK, raw)
		return
	}

	apiServer.serveTranslatedMovieDetail(writer, request, lang, raw)
}

func (apiServer *server) serveMovieReviews(writer http.ResponseWriter, request *http.Request, movieID string) {
	writer.Header().Add("Vary", "Cookie")
	lang := resolveRequestLanguage(request)
	if !isValidHexID(movieID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid movie_id format", map[string]string{
			"field": "movie_id",
		})
		return
	}

	page, pageSize, validationErr := parsePagination(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	query := url.Values{}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(pageSize))

	raw, err := apiServer.catalogClient.ListMovieReviews(request.Context(), movieID, query)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}

	if !apiServer.shouldTranslate(lang) {
		writer.Header().Set("Content-Language", defaultLangCode)
		writeRawJSON(writer, http.StatusOK, raw)
		return
	}

	apiServer.serveTranslatedReviewPage(writer, request, lang, raw)
}

func (apiServer *server) serveUserReviews(writer http.ResponseWriter, request *http.Request, userID string) {
	writer.Header().Add("Vary", "Cookie")
	lang := resolveRequestLanguage(request)
	if !users.IsValidFormat(userID) {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, "invalid user_id format", map[string]string{
			"field": "user_id",
		})
		return
	}
	if !apiServer.users.Exists(userID) {
		writeError(writer, http.StatusNotFound, ErrCodeNotFound, "user not found", nil)
		return
	}

	page, pageSize, validationErr := parsePagination(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	query := url.Values{}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(pageSize))

	raw, err := apiServer.catalogClient.ListUserReviews(request.Context(), userID, query)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}

	if !apiServer.shouldTranslate(lang) {
		writer.Header().Set("Content-Language", defaultLangCode)
		writeRawJSON(writer, http.StatusOK, raw)
		return
	}

	apiServer.serveTranslatedReviewPage(writer, request, lang, raw)
}

func (apiServer *server) shouldTranslate(lang string) bool {
	return lang == spanishLangCode && apiServer.stateTracker.CanTranslate() && apiServer.translatorClient != nil
}

func (apiServer *server) serveTranslatedMovieDetail(writer http.ResponseWriter, request *http.Request, lang string, raw json.RawMessage) {
	doc, err := decodeJSONObjectWithNumbers(raw)
	if err != nil {
		apiServer.fallbackEnglish(writer, raw, "decode movie detail failed", lang, err)
		return
	}

	preserveTerms := extractMoviePreserveTerms(doc)
	var items []clients.TranslateItem
	for _, field := range []string{"plot", "fullplot"} {
		if text, ok := doc[field].(string); ok && strings.TrimSpace(text) != "" {
			items = append(items, clients.TranslateItem{
				ID:            field,
				Text:          text,
				PreserveTerms: preserveTerms,
			})
		}
	}

	if len(items) == 0 {
		writer.Header().Set("Content-Language", lang)
		writeRawJSON(writer, http.StatusOK, raw)
		return
	}

	translated, err := apiServer.translateAllStrictly(request, lang, items)
	if err != nil {
		apiServer.fallbackEnglish(writer, raw, "movie detail translation degraded to english", lang, err)
		return
	}

	for field, val := range translated {
		doc[field] = val
	}
	writer.Header().Set("Content-Language", lang)
	writeJSON(writer, http.StatusOK, doc)
}

func (apiServer *server) serveTranslatedReviewPage(writer http.ResponseWriter, request *http.Request, lang string, raw json.RawMessage) {
	page, err := decodeJSONObjectWithNumbers(raw)
	if err != nil {
		apiServer.fallbackEnglish(writer, raw, "decode review page failed", lang, err)
		return
	}

	rawItems, ok := page["items"].([]any)
	if !ok || len(rawItems) == 0 {
		writer.Header().Set("Content-Language", lang)
		writeRawJSON(writer, http.StatusOK, raw)
		return
	}

	type reviewSlot struct {
		obj map[string]any
		id  string
	}
	var slots []reviewSlot
	var translateItems []clients.TranslateItem

	for i, elem := range rawItems {
		obj, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		comment, ok := obj["comment"].(string)
		if !ok || strings.TrimSpace(comment) == "" {
			continue
		}
		id := strconv.Itoa(i)
		slots = append(slots, reviewSlot{obj: obj, id: id})
		translateItems = append(translateItems, clients.TranslateItem{
			ID:   id,
			Text: comment,
		})
	}

	if len(translateItems) == 0 {
		writer.Header().Set("Content-Language", lang)
		writeRawJSON(writer, http.StatusOK, raw)
		return
	}

	translated, err := apiServer.translateAllStrictly(request, lang, translateItems)
	if err != nil {
		apiServer.fallbackEnglish(writer, raw, "reviews translation degraded to english", lang, err)
		return
	}

	for _, slot := range slots {
		slot.obj["comment"] = translated[slot.id]
	}
	writer.Header().Set("Content-Language", lang)
	writeJSON(writer, http.StatusOK, page)
}

func (apiServer *server) translateAllStrictly(request *http.Request, lang string, items []clients.TranslateItem) (map[string]string, error) {
	results, err := apiServer.translatorClient.Translate(request.Context(), lang, items)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]string, len(items))
	for _, res := range results {
		if res.Error != nil || res.Text == nil || strings.TrimSpace(*res.Text) == "" {
			return nil, clients.ErrDependencyUnavailable
		}
		byID[res.ID] = *res.Text
	}
	for _, it := range items {
		if _, ok := byID[it.ID]; !ok {
			return nil, clients.ErrDependencyUnavailable
		}
	}
	return byID, nil
}

func (apiServer *server) fallbackEnglish(writer http.ResponseWriter, raw json.RawMessage, msg, targetLang string, err error) {
	if apiServer.logger != nil {
		apiServer.logger.Warn(msg, "target_lang", targetLang, "err", err.Error())
	}
	writer.Header().Set("Content-Language", defaultLangCode)
	writeRawJSON(writer, http.StatusOK, raw)
}

func decodeJSONObjectWithNumbers(raw json.RawMessage) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var doc map[string]any
	if err := decoder.Decode(&doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func extractMoviePreserveTerms(doc map[string]any) []string {
	seen := make(map[string]struct{}, maxPreserveTerms)
	terms := make([]string, 0, maxPreserveTerms)

	appendTerm := func(raw string) {
		if len(terms) >= maxPreserveTerms {
			return
		}
		clean := strings.TrimSpace(raw)
		if clean == "" {
			return
		}
		if _, exists := seen[clean]; exists {
			return
		}
		seen[clean] = struct{}{}
		terms = append(terms, clean)
	}

	if title, ok := doc["title"].(string); ok {
		appendTerm(title)
	}
	for _, field := range []string{"directors", "cast"} {
		if list, ok := doc[field].([]any); ok {
			for _, elem := range list {
				if name, ok := elem.(string); ok {
					appendTerm(name)
				}
			}
		}
	}
	return terms
}
