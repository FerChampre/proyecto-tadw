package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

const exportFlushInterval = 100

func (apiServer *server) handleExportMovies(writer http.ResponseWriter, request *http.Request) {
	streamNDJSON(writer, request, apiServer, "export movies", apiServer.repo.StreamExportMovies)
}

func (apiServer *server) handleExportRatings(writer http.ResponseWriter, request *http.Request) {
	streamNDJSON(writer, request, apiServer, "export ratings", apiServer.repo.StreamExportRatings)
}

func streamNDJSON[T any](
	writer http.ResponseWriter,
	request *http.Request,
	apiServer *server,
	operation string,
	streamFn func(ctx context.Context, onReady func() error, emit func(T) error) error,
) {
	if !apiServer.stateTracker.CanExport() {
		currentState := apiServer.stateTracker.Current()
		writeError(writer, http.StatusServiceUnavailable, ErrCodeNotReady, "export unavailable during curation", map[string]string{
			"state": string(currentState),
		})
		return
	}

	responseCtrl := http.NewResponseController(writer)
	_ = responseCtrl.SetWriteDeadline(time.Time{})

	started := false
	onReady := func() error {
		started = true
		writer.Header().Set("Content-Type", "application/x-ndjson")
		writer.WriteHeader(http.StatusOK)
		return nil
	}

	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	count := 0
	emit := func(item T) error {
		if err := encoder.Encode(item); err != nil {
			return err
		}
		count++
		if count%exportFlushInterval == 0 {
			_ = responseCtrl.Flush()
		}
		return nil
	}

	if err := streamFn(request.Context(), onReady, emit); err != nil {
		if !started {
			apiServer.handleRepoError(writer, operation, err)
			return
		}
		apiServer.logger.Error("ndjson stream interrupted", "op", operation, "err", err.Error(), "streamed_items", count)
		return
	}
	_ = responseCtrl.Flush()
}
