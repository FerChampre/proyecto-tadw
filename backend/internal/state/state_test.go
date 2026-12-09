package state

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestParseState(t *testing.T) {
	for _, valid := range []string{"curation_started", "curation_finished", "indexed"} {
		if _, ok := Parse(valid); !ok {
			t.Fatalf("expected %q to parse", valid)
		}
	}
	for _, invalid := range []string{"", "initializing", "error", "INDEXED"} {
		if _, ok := Parse(invalid); ok {
			t.Fatalf("expected %q to be rejected", invalid)
		}
	}
}

func TestTrackerTransitionsAndTerminalIndexed(t *testing.T) {
	tracker := NewTracker()
	if tracker.Current() != Initializing {
		t.Fatalf("expected initializing, got %s", tracker.Current())
	}
	if tracker.Features() != (Features{Vote: false, Recommendations: false, Chat: false}) || tracker.CanTranslate() {
		t.Fatalf("unexpected features in initializing: %+v canTranslate=%v", tracker.Features(), tracker.CanTranslate())
	}

	if !tracker.Apply("msg-1", CurationStarted) {
		t.Fatalf("expected curation_started to apply")
	}
	if tracker.Features() != (Features{Vote: false, Recommendations: false, Chat: false}) || tracker.CanTranslate() {
		t.Fatalf("unexpected features in curation_started: %+v canTranslate=%v", tracker.Features(), tracker.CanTranslate())
	}

	// Duplicate message_id must be ignored.
	if tracker.Apply("msg-1", CurationFinished) {
		t.Fatalf("expected duplicate message_id to be ignored")
	}

	if !tracker.Apply("msg-2", CurationFinished) {
		t.Fatalf("expected curation_finished to apply")
	}
	if tracker.Features() != (Features{Vote: true, Recommendations: false, Chat: false}) || !tracker.CanTranslate() || tracker.CanChat() {
		t.Fatalf("unexpected features in curation_finished: %+v canTranslate=%v canChat=%v", tracker.Features(), tracker.CanTranslate(), tracker.CanChat())
	}

	if !tracker.Apply("msg-3", Indexed) {
		t.Fatalf("expected indexed to apply")
	}
	if tracker.Features() != (Features{Vote: true, Recommendations: true, Chat: true}) || !tracker.CanTranslate() || !tracker.CanChat() {
		t.Fatalf("unexpected features in indexed: %+v canTranslate=%v canChat=%v", tracker.Features(), tracker.CanTranslate(), tracker.CanChat())
	}

	encoded, err := json.Marshal(tracker.Features())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "translate") {
		t.Fatalf("Features JSON must not expose translate: %s", string(encoded))
	}
	if !strings.Contains(string(encoded), `"chat":true`) {
		t.Fatalf("Features JSON must expose chat: %s", string(encoded))
	}

	// Indexed is terminal; must never regress.
	if tracker.Apply("msg-4", CurationStarted) {
		t.Fatalf("expected regression from indexed to be rejected")
	}
	if tracker.Current() != Indexed {
		t.Fatalf("expected state to stay indexed, got %s", tracker.Current())
	}
}

func TestTrackerConcurrency(t *testing.T) {
	tracker := NewTracker()
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = tracker.Apply(fmt.Sprintf("s-%d", idx), CurationStarted)
			_ = tracker.Features()
			_ = tracker.Apply(fmt.Sprintf("f-%d", idx), CurationFinished)
			_ = tracker.Current()
			_ = tracker.Apply(fmt.Sprintf("i-%d", idx), Indexed)
		}(i)
	}
	wg.Wait()

	if tracker.Current() != Indexed {
		t.Fatalf("expected final state indexed, got %s", tracker.Current())
	}
}
