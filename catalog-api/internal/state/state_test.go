package state

import (
	"fmt"
	"sync"
	"testing"
)

func TestParse(t *testing.T) {
	for _, valid := range []string{"curation_started", "curation_finished", "indexed"} {
		if _, ok := Parse(valid); !ok {
			t.Fatalf("expected %q to parse", valid)
		}
	}
	for _, invalid := range []string{"", "initializing", "unknown", "INDEXED"} {
		if _, ok := Parse(invalid); ok {
			t.Fatalf("expected %q to be rejected", invalid)
		}
	}
}

func TestColdStartAndRareRollback(t *testing.T) {
	tracker := NewTracker()
	if tracker.Current() != Initializing {
		t.Fatalf("expected initial state initializing, got %s", tracker.Current())
	}
	if tracker.CanExport() || tracker.CanConsumeReviews() {
		t.Fatalf("expected export and consumer disabled in initializing")
	}

	if !tracker.Apply("msg-1", CurationStarted) {
		t.Fatalf("expected transition to curation_started")
	}
	if tracker.CanExport() || tracker.CanConsumeReviews() {
		t.Fatalf("expected export and consumer disabled in curation_started")
	}

	if !tracker.Apply("msg-2", CurationFinished) {
		t.Fatalf("expected transition to curation_finished")
	}
	if !tracker.CanExport() || !tracker.CanConsumeReviews() {
		t.Fatalf("expected export and consumer enabled in curation_finished")
	}

	// Rare T1 transition before indexed: curation_finished -> curation_started
	if !tracker.Apply("msg-3", CurationStarted) {
		t.Fatalf("expected rare rollback curation_finished -> curation_started to apply")
	}
	if tracker.CanExport() || tracker.CanConsumeReviews() {
		t.Fatalf("expected export and consumer disabled after rollback to curation_started")
	}

	if !tracker.Apply("msg-4", CurationFinished) {
		t.Fatalf("expected transition back to curation_finished")
	}
	if !tracker.Apply("msg-5", Indexed) {
		t.Fatalf("expected transition to indexed")
	}
	if !tracker.CanExport() || !tracker.CanConsumeReviews() {
		t.Fatalf("expected export and consumer enabled in indexed")
	}
}

func TestIndexedIsTerminalAndDeduplicatesReplays(t *testing.T) {
	tracker := NewTracker()

	if !tracker.Apply("m1", CurationStarted) {
		t.Fatalf("expected m1 applied")
	}
	if !tracker.Apply("m2", CurationFinished) {
		t.Fatalf("expected m2 applied")
	}
	if !tracker.Apply("m3", Indexed) {
		t.Fatalf("expected m3 applied")
	}

	// Drain notification channel before replay test.
	select {
	case <-tracker.Notify():
	default:
	}

	// Replay same message IDs on reconnect from stream offset first.
	if tracker.Apply("m1", CurationStarted) {
		t.Fatalf("expected duplicate m1 to be ignored")
	}
	if tracker.Apply("m2", CurationFinished) {
		t.Fatalf("expected duplicate m2 to be ignored")
	}
	if tracker.Apply("m3", Indexed) {
		t.Fatalf("expected duplicate m3 to be ignored")
	}

	// Even a brand new message_id cannot regress from indexed.
	if tracker.Apply("m4", CurationStarted) {
		t.Fatalf("expected regression from indexed to be rejected")
	}
	if tracker.Apply("m5", CurationFinished) {
		t.Fatalf("expected regression from indexed to curation_finished to be rejected")
	}
	if tracker.Current() != Indexed {
		t.Fatalf("expected state to remain indexed, got %s", tracker.Current())
	}

	select {
	case <-tracker.Notify():
		t.Fatalf("expected no notification during replay or rejected regression")
	default:
	}
}

func TestWarmStartDirectIndexed(t *testing.T) {
	tracker := NewTracker()
	if !tracker.Apply("warm-1", Indexed) {
		t.Fatalf("expected direct warm start to indexed")
	}
	if !tracker.CanExport() || !tracker.CanConsumeReviews() {
		t.Fatalf("expected enabled in indexed")
	}
}

func TestConcurrentAccess(t *testing.T) {
	tracker := NewTracker()
	var workerGroup sync.WaitGroup

	for workerIndex := 0; workerIndex < 8; workerIndex++ {
		workerGroup.Add(1)
		go func(workerID int) {
			defer workerGroup.Done()
			for iteration := 0; iteration < 100; iteration++ {
				_ = tracker.Current()
				_ = tracker.CanExport()
				_ = tracker.CanConsumeReviews()
				tracker.Apply(fmt.Sprintf("g%d-%d", workerID, iteration), CurationFinished)
			}
		}(workerIndex)
	}

	workerGroup.Add(1)
	go func() {
		defer workerGroup.Done()
		tracker.Apply("final", Indexed)
	}()

	workerGroup.Wait()
	if tracker.Current() != Indexed {
		t.Fatalf("expected final state indexed, got %s", tracker.Current())
	}
}
