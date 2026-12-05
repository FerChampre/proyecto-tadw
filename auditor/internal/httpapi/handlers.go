package httpapi

import (
	"net/http"
)

func (apiServer *server) handleHealth(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (apiServer *server) handleNotFound(writer http.ResponseWriter, _ *http.Request) {
	writeError(writer, http.StatusNotFound, ErrCodeNotFound, "route not found", nil)
}

func (apiServer *server) handleSummary(writer http.ResponseWriter, request *http.Request) {
	summary, err := apiServer.reader.GetSummary(request.Context())
	if err != nil {
		if apiServer.logger != nil {
			apiServer.logger.Error("mongodb operation failed", "op", "get summary", "err", err.Error())
		}
		writeError(writer, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, "database temporarily unavailable", nil)
		return
	}
	writeJSON(writer, http.StatusOK, summary)
}

func (apiServer *server) handleRecords(writer http.ResponseWriter, request *http.Request) {
	filter, validationErr := parseRecordFilter(request.URL.Query())
	if validationErr != nil {
		writeError(writer, http.StatusBadRequest, ErrCodeInvalidRequest, validationErr.message, map[string]string{
			"field": validationErr.field,
		})
		return
	}

	recordsPage, err := apiServer.reader.ListRecords(request.Context(), filter)
	if err != nil {
		if apiServer.logger != nil {
			apiServer.logger.Error("mongodb operation failed", "op", "list records", "err", err.Error())
		}
		writeError(writer, http.StatusServiceUnavailable, ErrCodeDependencyUnavailable, "database temporarily unavailable", nil)
		return
	}
	writeJSON(writer, http.StatusOK, recordsPage)
}
