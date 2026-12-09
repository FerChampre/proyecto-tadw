package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// errNothingTranslated means translator answered 200 but no item came back with a usable translation.
var errNothingTranslated = errors.New("translator returned no usable translation")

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

	hydratedPage, hydratedRaw, err := apiServer.hydrateUserReviewsPage(request.Context(), raw)
	if err != nil {
		apiServer.handleUpstreamError(writer, "catalog-api", err)
		return
	}

	if !apiServer.shouldTranslate(lang) {
		writer.Header().Set("Content-Language", defaultLangCode)
		writeRawJSON(writer, http.StatusOK, hydratedRaw)
		return
	}

	apiServer.serveTranslatedReviewPageMap(writer, request, lang, hydratedPage, hydratedRaw)
}

func (apiServer *server) hydrateUserReviewsPage(ctx context.Context, raw json.RawMessage) (map[string]any, json.RawMessage, error) {
	page, err := decodeJSONObjectWithNumbers(raw)
	if err != nil || page == nil {
		return nil, nil, fmt.Errorf("%w: decode user reviews page: %v", clients.ErrDependencyUnavailable, err)
	}

	rawItems, ok := page["items"].([]any)
	if !ok || len(rawItems) == 0 {
		return page, raw, nil
	}

	seenIDs := make(map[string]struct{}, len(rawItems))
	validIDs := make([]string, 0, len(rawItems))
	for _, elem := range rawItems {
		obj, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		movieID, _ := obj["movie_id"].(string)
		if !isValidHexID(movieID) {
			continue
		}
		if _, exists := seenIDs[movieID]; exists {
			continue
		}
		seenIDs[movieID] = struct{}{}
		validIDs = append(validIDs, movieID)
	}

	var byID map[string]clients.MovieSummary
	if len(validIDs) > 0 {
		summaries, err := apiServer.catalogClient.GetMoviesByIDs(ctx, validIDs)
		if err != nil {
			return nil, nil, err
		}
		byID = make(map[string]clients.MovieSummary, len(summaries))
		for _, summary := range summaries {
			if summary.Genres == nil {
				summary.Genres = []string{}
			}
			byID[summary.ID] = summary
		}
	}

	for _, elem := range rawItems {
		obj, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		movieID, _ := obj["movie_id"].(string)
		if isValidHexID(movieID) {
			if summary, found := byID[movieID]; found {
				obj["movie"] = summary
				continue
			}
		}
		obj["movie"] = nil
	}

	hydratedRaw, err := json.Marshal(page)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: encode hydrated user reviews page: %v", clients.ErrDependencyUnavailable, err)
	}
	return page, hydratedRaw, nil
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

	translated, err := apiServer.translateBestEffort(request, lang, items)
	if err != nil {
		apiServer.fallbackEnglish(writer, raw, "movie detail translation degraded to english", lang, err)
		return
	}

	for field, val := range translated {
		doc[field] = val
	}
	apiServer.setTranslatedContentLanguage(writer, lang, len(translated), len(items), "movie detail")
	writeJSON(writer, http.StatusOK, doc)
}

func (apiServer *server) serveTranslatedReviewPage(writer http.ResponseWriter, request *http.Request, lang string, raw json.RawMessage) {
	page, err := decodeJSONObjectWithNumbers(raw)
	if err != nil {
		apiServer.fallbackEnglish(writer, raw, "decode review page failed", lang, err)
		return
	}
	apiServer.serveTranslatedReviewPageMap(writer, request, lang, page, raw)
}

func (apiServer *server) serveTranslatedReviewPageMap(writer http.ResponseWriter, request *http.Request, lang string, page map[string]any, fallbackRaw json.RawMessage) {
	rawItems, ok := page["items"].([]any)
	if !ok || len(rawItems) == 0 {
		writer.Header().Set("Content-Language", lang)
		writeRawJSON(writer, http.StatusOK, fallbackRaw)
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
		writeRawJSON(writer, http.StatusOK, fallbackRaw)
		return
	}

	translated, err := apiServer.translateBestEffort(request, lang, translateItems)
	if err != nil {
		apiServer.fallbackEnglish(writer, fallbackRaw, "reviews translation degraded to english", lang, err)
		return
	}

	for _, slot := range slots {
		if text, ok := translated[slot.id]; ok {
			slot.obj["comment"] = text
		}
	}
	apiServer.setTranslatedContentLanguage(writer, lang, len(translated), len(translateItems), "reviews")
	writeJSON(writer, http.StatusOK, page)
}

// translateBestEffort returns the usable translations keyed by item ID (05 §1.1). A failed call to
// translator (transport, timeout, non-200 status or item-count mismatch) is an error. Otherwise each item
// that came back with an error or a blank text is left out, so the caller keeps its original English text.
// If no item is usable, it returns errNothingTranslated and the caller degrades to English.
func (apiServer *server) translateBestEffort(request *http.Request, lang string, items []clients.TranslateItem) (map[string]string, error) {
	results, err := apiServer.translatorClient.Translate(request.Context(), lang, items)
	if err != nil {
		return nil, err
	}
	requested := make(map[string]struct{}, len(items))
	for _, it := range items {
		requested[it.ID] = struct{}{}
	}
	byID := make(map[string]string, len(items))
	for _, res := range results {
		if _, ok := requested[res.ID]; !ok {
			continue
		}
		if res.Error != nil || res.Text == nil || strings.TrimSpace(*res.Text) == "" {
			continue
		}
		byID[res.ID] = *res.Text
	}
	if len(byID) == 0 {
		return nil, errNothingTranslated
	}
	return byID, nil
}

// setTranslatedContentLanguage sets Content-Language for a response where translated of total texts are
// in lang and the rest kept the original English: "es" when all were translated, "es, en" otherwise.
func (apiServer *server) setTranslatedContentLanguage(writer http.ResponseWriter, lang string, translated, total int, what string) {
	if translated >= total {
		writer.Header().Set("Content-Language", lang)
		return
	}
	if apiServer.logger != nil {
		apiServer.logger.Warn(what+" partially translated, untranslated texts kept in english",
			"target_lang", lang, "translated", translated, "untranslated", total-translated)
	}
	writer.Header().Set("Content-Language", lang+", "+defaultLangCode)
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
