package messaging

import (
	"context"
	"time"
)

const initialBackoff = time.Second

// Backoff computes bounded exponential backoff delays starting at 1s.
type Backoff struct {
	max     time.Duration
	current time.Duration
}

// NewBackoff creates an exponential backoff bounded by maxDelay.
func NewBackoff(maxDelay time.Duration) *Backoff {
	if maxDelay < initialBackoff {
		maxDelay = initialBackoff
	}
	return &Backoff{
		max:     maxDelay,
		current: initialBackoff,
	}
}

// Next returns the current delay and advances the internal backoff up to max.
func (backoff *Backoff) Next() time.Duration {
	delay := backoff.current
	next := backoff.current * 2
	if next > backoff.max {
		next = backoff.max
	}
	backoff.current = next
	return delay
}

// Reset restores the backoff delay to 1s.
func (backoff *Backoff) Reset() {
	backoff.current = initialBackoff
}

// Sleep waits for delay or returns early if ctx is canceled.
func Sleep(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
