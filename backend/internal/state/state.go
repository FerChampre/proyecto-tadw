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

// Features reflects which backend capabilities are enabled for the current state.
type Features struct {
	Vote            bool `json:"vote"`
	Recommendations bool `json:"recommendations"`
	Chat            bool `json:"chat"`
}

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
}

// NewTracker creates a Tracker starting in Initializing state.
func NewTracker() *Tracker {
	return &Tracker{
		current:        Initializing,
		seenMessageIDs: make(map[string]struct{}),
	}
}

// Current returns the current system state.
func (tracker *Tracker) Current() State {
	tracker.mu.RLock()
	defer tracker.mu.RUnlock()
	return tracker.current
}

// Features returns the feature flags derived from the current system state.
func (tracker *Tracker) Features() Features {
	current := tracker.Current()
	curationDone := current == CurationFinished || current == Indexed
	indexed := current == Indexed
	return Features{
		Vote:            curationDone,
		Recommendations: indexed,
		Chat:            indexed,
	}
}

// CanVote reports whether submitting new reviews is enabled.
func (tracker *Tracker) CanVote() bool {
	return tracker.Features().Vote
}

// CanRecommend reports whether recommendation endpoints are enabled.
func (tracker *Tracker) CanRecommend() bool {
	return tracker.Features().Recommendations
}

// CanTranslate reports whether dynamic translation is enabled (curation_finished or indexed).
func (tracker *Tracker) CanTranslate() bool {
	current := tracker.Current()
	return current == CurationFinished || current == Indexed
}

// CanChat reports whether conversational chatbot endpoints are enabled (indexed only).
func (tracker *Tracker) CanChat() bool {
	return tracker.Features().Chat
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
	return true
}
