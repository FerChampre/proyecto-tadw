package state

import "sync"

// State represents the system lifecycle state tracked via RabbitMQ system.state.
type State string

const (
	Initializing     State = "initializing"
	CurationStarted  State = "curation_started"
	CurationFinished State = "curation_finished"
	Indexed          State = "indexed"
)

// Parse converts a published system.state string to a valid State.
// Note: "initializing" is never published on the stream and is rejected by Parse.
func Parse(rawState string) (State, bool) {
	switch State(rawState) {
	case CurationStarted:
		return CurationStarted, true
	case CurationFinished:
		return CurationFinished, true
	case Indexed:
		return Indexed, true
	default:
		return "", false
	}
}

// Tracker maintains the thread-safe system state with terminal indexed semantics
// and message_id deduplication across stream reconnect replays.
type Tracker struct {
	mu             sync.RWMutex
	current        State
	seenMessageIDs map[string]struct{}
	notifyCh       chan struct{}
}

// NewTracker creates a Tracker starting in Initializing state.
func NewTracker() *Tracker {
	return &Tracker{
		current:        Initializing,
		seenMessageIDs: make(map[string]struct{}),
		notifyCh:       make(chan struct{}, 1),
	}
}

// Current returns the current system state.
func (tracker *Tracker) Current() State {
	tracker.mu.RLock()
	defer tracker.mu.RUnlock()
	return tracker.current
}

// CanExport reports whether NDJSON export endpoints are enabled.
func (tracker *Tracker) CanExport() bool {
	return allowsPostCuration(tracker.Current())
}

// CanConsumeReviews reports whether the review-ingest consumer should run.
func (tracker *Tracker) CanConsumeReviews() bool {
	return allowsPostCuration(tracker.Current())
}

func allowsPostCuration(currentState State) bool {
	return currentState == CurationFinished || currentState == Indexed
}

// Notify returns a channel signaled whenever the current state changes.
func (tracker *Tracker) Notify() <-chan struct{} {
	return tracker.notifyCh
}

// Apply updates the state from a system.state message.
// Duplicate messageIDs are ignored, and once Indexed is reached the state never regresses.
func (tracker *Tracker) Apply(messageID string, nextState State) bool {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	if messageID != "" {
		if _, seen := tracker.seenMessageIDs[messageID]; seen {
			return false
		}
		tracker.seenMessageIDs[messageID] = struct{}{}
	}

	if tracker.current == Indexed {
		return false
	}
	if tracker.current == nextState {
		return false
	}

	tracker.current = nextState
	select {
	case tracker.notifyCh <- struct{}{}:
	default:
	}
	return true
}
