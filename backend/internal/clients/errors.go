package clients

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const maxUpstreamBodyBytes = 16 * 1024 * 1024 // 16 MiB

var (
	// ErrNotFound indicates the downstream service returned HTTP 404.
	ErrNotFound = errors.New("upstream resource not found")
	// ErrDependencyUnavailable indicates timeout, network error, 5xx, or invalid upstream payload.
	ErrDependencyUnavailable = errors.New("upstream dependency unavailable")
)

// BadRequestError preserves a valid JSON 400 error body returned by a downstream service.
type BadRequestError struct {
	Body json.RawMessage
}

func (err *BadRequestError) Error() string {
	return "upstream invalid_request"
}

func readLimitedBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxUpstreamBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUpstreamBodyBytes {
		return nil, fmt.Errorf("upstream response exceeded %d bytes", maxUpstreamBodyBytes)
	}
	return data, nil
}

func mapRawJSONResponse(resp *http.Response) (json.RawMessage, error) {
	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %v", ErrDependencyUnavailable, err)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		if !json.Valid(body) {
			return nil, fmt.Errorf("%w: upstream returned invalid JSON", ErrDependencyUnavailable)
		}
		return json.RawMessage(body), nil
	case http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusBadRequest:
		if json.Valid(body) {
			return nil, &BadRequestError{Body: json.RawMessage(body)}
		}
		return nil, fmt.Errorf("%w: upstream 400 with invalid JSON", ErrDependencyUnavailable)
	default:
		return nil, fmt.Errorf("%w: unexpected upstream status %d", ErrDependencyUnavailable, resp.StatusCode)
	}
}
