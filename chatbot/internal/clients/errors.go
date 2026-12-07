package clients

import (
	"errors"
	"io"
)

const maxResponseBytes = 4 << 20

var (
	ErrDependencyUnavailable = errors.New("dependency unavailable")
	ErrNotFound              = errors.New("resource not found")
)

func readLimitedBody(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxResponseBytes))
}
