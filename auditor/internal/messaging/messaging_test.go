package messaging

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"dcic-flix26/auditor/internal/domain"
)

type fakeDelivery struct {
	body        []byte
	acked       int
	nacked      int
	lastNackReq bool
}

func (f *fakeDelivery) Body() []byte { return f.body }
func (f *fakeDelivery) Ack(bool) error {
	f.acked++
	return nil
}
func (f *fakeDelivery) Nack(_ bool, requeue bool) error {
	f.nacked++
	f.lastNackReq = requeue
	return nil
}

type fakeWriter struct {
	calls     int
	failUntil int
	inserted  []domain.AuditRecord
}

func (w *fakeWriter) InsertRecord(_ context.Context, record domain.AuditRecord) error {
	w.calls++
	if w.calls <= w.failUntil {
		return errors.New("mongo connection timeout")
	}
	w.inserted = append(w.inserted, record)
	return nil
}

func validEventJSON() []byte {
	return []byte(`{
		"message_id": "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		"schema_version": 1,
		"emitted_by": "sanitizer",
		"emitted_at": "2026-12-04T14:03:22.120Z",
		"record": {
			"record_id": "11111111-2222-5333-8444-555555555555",
			"category": "invalid_year",
			"action": "normalized",
			"collection": "movies",
			"document_id": "573a13a4f29313caabd10527",
			"field": "year",
			"before": "2010è",
			"after": 2010,
			"source": "rule",
			"justification": null,
			"occurred_at": "2026-12-04T14:03:22.120Z"
		}
	}`)
}

func TestBackoffProgressionAndReset(t *testing.T) {
	b := NewBackoff(4 * time.Second)
	got := []time.Duration{b.Next(), b.Next(), b.Next(), b.Next()}
	want := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected backoff sequence: got %v, want %v", got, want)
	}
	b.Reset()
	if first := b.Next(); first != 1*time.Second {
		t.Fatalf("expected reset to 1s, got %v", first)
	}
}

func TestChangeProcessorAckDLQAndTransientRetries(t *testing.T) {
	// 1. Valid record -> Ack
	writer := &fakeWriter{}
	proc := NewChangeProcessor(writer, 8*time.Second, nil)
	del := &fakeDelivery{body: validEventJSON()}
	proc.Process(context.Background(), del)
	if del.acked != 1 || del.nacked != 0 || len(writer.inserted) != 1 {
		t.Fatalf("expected valid delivery to insert and ack: acked=%d nacked=%d inserted=%d", del.acked, del.nacked, len(writer.inserted))
	}

	// 2. Duplicate delivery (InsertRecord idempotent nil) -> Ack
	delDup := &fakeDelivery{body: validEventJSON()}
	proc.Process(context.Background(), delDup)
	if delDup.acked != 1 || delDup.nacked != 0 {
		t.Fatalf("expected duplicate delivery to ack: acked=%d nacked=%d", delDup.acked, delDup.nacked)
	}

	// 3. Invalid message -> Nack(requeue=false) to DLQ, no InsertRecord
	writerBad := &fakeWriter{}
	procBad := NewChangeProcessor(writerBad, 8*time.Second, nil)
	delBad := &fakeDelivery{body: []byte(`{"schema_version":2,"record":{}}`)}
	procBad.Process(context.Background(), delBad)
	if delBad.nacked != 1 || delBad.lastNackReq || delBad.acked != 0 || writerBad.calls != 0 {
		t.Fatalf("expected invalid delivery nacked without requeue: acked=%d nacked=%d requeue=%v calls=%d",
			delBad.acked, delBad.nacked, delBad.lastNackReq, writerBad.calls)
	}

	// 4. Transient MongoDB errors -> bounded backoff retries then Ack
	writerRetry := &fakeWriter{failUntil: 3}
	var delays []time.Duration
	procRetry := NewChangeProcessor(writerRetry, 4*time.Second, nil)
	procRetry.sleep = func(_ context.Context, d time.Duration) bool {
		delays = append(delays, d)
		return true
	}
	delRetry := &fakeDelivery{body: validEventJSON()}
	procRetry.Process(context.Background(), delRetry)
	if delRetry.acked != 1 || delRetry.nacked != 0 || writerRetry.calls != 4 {
		t.Fatalf("expected 4 insert calls and 1 ack: calls=%d acked=%d nacked=%d", writerRetry.calls, delRetry.acked, delRetry.nacked)
	}
	if !reflect.DeepEqual(delays, []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second}) {
		t.Fatalf("unexpected retry delays: %v", delays)
	}

	// 5. Context canceled while retrying -> returns without Ack or Nack
	ctx, cancel := context.WithCancel(context.Background())
	writerCancel := &fakeWriter{failUntil: 10}
	procCancel := NewChangeProcessor(writerCancel, 4*time.Second, nil)
	procCancel.sleep = func(_ context.Context, _ time.Duration) bool {
		cancel()
		return false
	}
	delCancel := &fakeDelivery{body: validEventJSON()}
	procCancel.Process(ctx, delCancel)
	if delCancel.acked != 0 || delCancel.nacked != 0 {
		t.Fatalf("expected no ack or nack on canceled context: acked=%d nacked=%d", delCancel.acked, delCancel.nacked)
	}
}

func TestRunConsumerLoopReconnectsWithBoundedBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var delays []time.Duration
	attempt := 0
	consumedSessions := 0

	runConsumerLoop(
		ctx,
		4*time.Second,
		func(_ context.Context, onConnected func()) error {
			attempt++
			switch attempt {
			case 1, 2:
				return errors.New("broker unreachable")
			case 3:
				onConnected()
				consumedSessions++
				return errors.New("broker connection dropped")
			case 4, 5, 6:
				return errors.New("broker still down")
			case 7:
				onConnected()
				consumedSessions++
				cancel()
				return context.Canceled
			default:
				return nil
			}
		},
		func(_ context.Context, d time.Duration) bool {
			delays = append(delays, d)
			return true
		},
		nil,
	)

	if consumedSessions != 2 {
		t.Fatalf("expected 2 resumed consumption sessions, got %d", consumedSessions)
	}
	wantDelays := []time.Duration{
		1 * time.Second, 2 * time.Second, // initial failures before session 1
		1 * time.Second,                  // reset after session 1 connected, then dropped
		2 * time.Second, 4 * time.Second, 4 * time.Second, // bounded backoff before session 2
	}
	if !reflect.DeepEqual(delays, wantDelays) {
		t.Fatalf("unexpected reconnect backoff delays: got %v, want %v", delays, wantDelays)
	}
}
