package translation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dcic-flix26/llm-adapter/internal/concurrency"
	"dcic-flix26/llm-adapter/internal/inference"
	"dcic-flix26/llm-adapter/internal/provider"
)

type scriptedTranslator struct {
	delay   time.Duration
	respond func(ctx context.Context, targetLang string, item provider.TranslationItem) (string, error)
	calls   atomic.Int32
}

func (s *scriptedTranslator) Translate(ctx context.Context, targetLang string, item provider.TranslationItem) (string, error) {
	s.calls.Add(1)
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if s.respond != nil {
		return s.respond(ctx, targetLang, item)
	}
	return "[" + targetLang + "] " + item.Text, nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestTranslatePreservesOrderAndIsolatesInvalidOutput(t *testing.T) {
	p := &scriptedTranslator{respond: func(_ context.Context, lang string, item provider.TranslationItem) (string, error) {
		if item.ID == "bad" {
			return "", fmt.Errorf("%w: json roto", provider.ErrUnreadable)
		}
		if item.ID == "empty" {
			return "   ", nil
		}
		return fmt.Sprintf("[%s] %s", lang, item.Text), nil
	}}
	svc := New(p, concurrency.NewSemaphore(4), time.Second, discardLogger())
	items := []provider.TranslationItem{
		{ID: "a", Text: "Hello"},
		{ID: "bad", Text: "Broken"},
		{ID: "empty", Text: "Blank"},
		{ID: "b", Text: "World"},
	}

	results, stats, err := svc.Translate(context.Background(), "es", items)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Calls != 4 || stats.Invalid != 2 || stats.Unreadable != 1 {
		t.Fatalf("stats %+v", stats)
	}
	if len(results) != 4 {
		t.Fatalf("len %d", len(results))
	}
	if results[0].ID != "a" || *results[0].Text != "[es] Hello" || results[0].Error != nil {
		t.Fatalf("res[0]=%+v", results[0])
	}
	if results[1].ID != "bad" || results[1].Text != nil || *results[1].Error != ErrorInvalidOutput {
		t.Fatalf("res[1]=%+v", results[1])
	}
	if results[2].ID != "empty" || results[2].Text != nil || *results[2].Error != ErrorInvalidOutput {
		t.Fatalf("res[2]=%+v", results[2])
	}
	if results[3].ID != "b" || *results[3].Text != "[es] World" || results[3].Error != nil {
		t.Fatalf("res[3]=%+v", results[3])
	}
}

func TestTranslatePropagatesUnavailableAndConfigErrors(t *testing.T) {
	for _, want := range []error{provider.ErrUnavailable, provider.ErrConfig} {
		p := &scriptedTranslator{respond: func(context.Context, string, provider.TranslationItem) (string, error) {
			return "", fmt.Errorf("%w: fail", want)
		}}
		svc := New(p, concurrency.NewSemaphore(2), time.Second, discardLogger())
		_, _, err := svc.Translate(context.Background(), "es", []provider.TranslationItem{{ID: "1", Text: "Hi"}, {ID: "2", Text: "Bye"}})
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
}

// combinedFake comparte el conteo global entre Infer y Translate para verificar el semáforo único.
type combinedFake struct {
	inFlight    atomic.Int32
	maxInFlight atomic.Int32
}

func (c *combinedFake) recordEnter() {
	cur := c.inFlight.Add(1)
	for {
		prev := c.maxInFlight.Load()
		if cur <= prev || c.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
}

func (c *combinedFake) Infer(ctx context.Context, items []provider.Item) ([]provider.Output, error) {
	c.recordEnter()
	defer c.inFlight.Add(-1)
	time.Sleep(15 * time.Millisecond)
	return provider.Fake{}.Infer(ctx, items)
}

func (c *combinedFake) Translate(ctx context.Context, lang string, item provider.TranslationItem) (string, error) {
	c.recordEnter()
	defer c.inFlight.Add(-1)
	time.Sleep(15 * time.Millisecond)
	return provider.Fake{}.Translate(ctx, lang, item)
}

func TestSharedSemaphoreBetweenInferenceAndTranslation(t *testing.T) {
	const limit = 2
	sem := concurrency.NewSemaphore(limit)
	prov := &combinedFake{}
	inferSvc := inference.NewWithSemaphore(prov, 1, sem, 2*time.Second, discardLogger())
	transSvc := New(prov, sem, 2*time.Second, discardLogger())

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		items := make([]provider.Item, 6)
		for i := range items {
			items[i] = provider.Item{ID: fmt.Sprintf("r%d", i), Text: "Good"}
		}
		if _, _, err := inferSvc.Infer(context.Background(), items); err != nil {
			t.Errorf("Infer error: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		items := make([]provider.TranslationItem, 6)
		for i := range items {
			items[i] = provider.TranslationItem{ID: fmt.Sprintf("t%d", i), Text: "Good"}
		}
		if _, _, err := transSvc.Translate(context.Background(), "es", items); err != nil {
			t.Errorf("Translate error: %v", err)
		}
	}()
	wg.Wait()

	if maxSeen := prov.maxInFlight.Load(); maxSeen > limit || maxSeen == 0 {
		t.Fatalf("combined maxInFlight = %d, want between 1 and %d", maxSeen, limit)
	}
}
