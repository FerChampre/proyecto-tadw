package translation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dcic-flix26/translator/internal/cache"
	"dcic-flix26/translator/internal/client"
)

type fakeClient struct {
	calls     atomic.Int32
	itemCount atomic.Int32
	fn        func(ctx context.Context, targetLang string, items []client.TranslateItem) ([]client.TranslateResult, error)
}

func (f *fakeClient) Translate(ctx context.Context, targetLang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
	f.calls.Add(1)
	f.itemCount.Add(int32(len(items)))
	if f.fn != nil {
		return f.fn(ctx, targetLang, items)
	}
	out := make([]client.TranslateResult, len(items))
	for i, it := range items {
		txt := fmt.Sprintf("[%s] %s", targetLang, it.Text)
		out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
	}
	return out, nil
}

type failingStore struct{}

func (failingStore) GetMany(context.Context, []string) (map[string]string, error) {
	return nil, errors.New("sqlite read error")
}
func (failingStore) PutMany(context.Context, string, map[string]string) error {
	return errors.New("sqlite write error")
}
func (failingStore) Close() error { return nil }

func newTempStore(t *testing.T) *cache.SQLiteStore {
	t.Helper()
	store, err := cache.OpenSQLite(filepath.Join(t.TempDir(), "t.db"), 1000, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestBypassEnglishSkipsCacheAndClient(t *testing.T) {
	fc := &fakeClient{}
	svc := New(failingStore{}, fc, 20, time.Second, discardLogger())

	res, stats, err := svc.Translate(context.Background(), "en", []InputItem{
		{ID: "plot", Text: "Original text"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fc.calls.Load() != 0 || stats.CacheHits != 0 || len(res) != 1 || *res[0].Text != "Original text" || res[0].Cached {
		t.Fatalf("unexpected res=%+v stats=%+v calls=%d", res, stats, fc.calls.Load())
	}
}

func TestIntraBatchDedupAndCacheHit(t *testing.T) {
	store := newTempStore(t)
	fc := &fakeClient{}
	svc := New(store, fc, 20, time.Second, discardLogger())

	// plot == fullplot debe deduparse a una sola llamada a llm-adapter
	res, stats, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "plot", Text: "Same story", PreserveTerms: []string{"Matrix"}},
		{ID: "fullplot", Text: "  Same story  ", PreserveTerms: []string{"Matrix"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fc.itemCount.Load() != 1 || stats.Deduped != 1 || stats.CacheMisses != 1 {
		t.Fatalf("expected 1 deduped call, got calls=%d items=%d stats=%+v", fc.calls.Load(), fc.itemCount.Load(), stats)
	}
	if *res[0].Text != "[es] Same story" || *res[1].Text != "[es] Same story" || res[0].Cached || res[1].Cached {
		t.Fatalf("res=%+v", res)
	}

	// Segunda llamada debe salir 100% de SQLite sin tocar fc
	res2, stats2, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "plot", Text: "Same story", PreserveTerms: []string{"Matrix"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fc.calls.Load() != 1 || stats2.CacheHits != 1 || !res2[0].Cached || *res2[0].Text != "[es] Same story" {
		t.Fatalf("expected cache hit: res2=%+v stats2=%+v calls=%d", res2, stats2, fc.calls.Load())
	}
}

func TestConcurrentSingleflightAndNeverCachesErrors(t *testing.T) {
	store := newTempStore(t)
	var gate sync.WaitGroup
	gate.Add(1)
	fc := &fakeClient{fn: func(_ context.Context, lang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		gate.Wait()
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			if it.Text == "broken" {
				errCode := ErrorInvalidOutput
				out[i] = client.TranslateResult{ID: it.ID, Error: &errCode}
				continue
			}
			txt := "[" + lang + "] " + it.Text
			out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
		}
		return out, nil
	}}
	svc := New(store, fc, 20, 2*time.Second, discardLogger())

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	results := make([][]OutputItem, 4)
	for i := range 4 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, _, err := svc.Translate(context.Background(), "es", []InputItem{
				{ID: "ok", Text: "shared plot"},
				{ID: "bad", Text: "broken"},
			})
			results[idx] = res
			errs <- err
		}(i)
	}
	time.Sleep(25 * time.Millisecond)
	gate.Done()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	if fc.calls.Load() != 1 {
		t.Fatalf("expected 1 singleflight batch call across 4 goroutines, got %d", fc.calls.Load())
	}
	for i, res := range results {
		if *res[0].Text != "[es] shared plot" || res[1].Text != nil || *res[1].Error != ErrorInvalidOutput {
			t.Fatalf("goroutine %d unexpected res=%+v", i, res)
		}
	}

	// El ítem válido se cacheó; "broken" NO se cacheó y vuelve a consultar fc
	resAgain, _, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "ok", Text: "shared plot"},
		{ID: "bad", Text: "broken"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fc.calls.Load() != 2 || !resAgain[0].Cached || resAgain[1].Cached || *resAgain[1].Error != ErrorInvalidOutput {
		t.Fatalf("expected invalid_output not cached: calls=%d resAgain=%+v", fc.calls.Load(), resAgain)
	}
}

func TestPartialBatchFailurePersistsPriorBatchesAndReturns503Error(t *testing.T) {
	store := newTempStore(t)
	batchNum := 0
	fc := &fakeClient{fn: func(_ context.Context, lang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		batchNum++
		if batchNum == 2 {
			return nil, fmt.Errorf("%w: second batch failed", client.ErrUnavailable)
		}
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			txt := "[" + lang + "] " + it.Text
			out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
		}
		return out, nil
	}}
	// batchSize = 2 -> 3 ítems producen 2 lotes (2 + 1)
	svc := New(store, fc, 2, time.Second, discardLogger())
	_, _, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "1", Text: "one"},
		{ID: "2", Text: "two"},
		{ID: "3", Text: "three"},
	})
	if !errors.Is(err, client.ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}

	// Los 2 primeros ítems ya quedaron guardados en SQLite; en el reintento solo se pide el 3ero
	res, stats, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "1", Text: "one"},
		{ID: "2", Text: "two"},
		{ID: "3", Text: "three"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.CacheHits != 2 || stats.CacheMisses != 1 || !res[0].Cached || !res[1].Cached || res[2].Cached {
		t.Fatalf("expected 2 hits + 1 miss, got stats=%+v res=%+v", stats, res)
	}
}

func TestStoreErrorsDegradeGracefully(t *testing.T) {
	fc := &fakeClient{}
	svc := New(failingStore{}, fc, 20, time.Second, discardLogger())
	res, _, err := svc.Translate(context.Background(), "es", []InputItem{{ID: "1", Text: "Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	if *res[0].Text != "[es] Hello" || res[0].Cached {
		t.Fatalf("res=%+v", res)
	}
}

func TestCallerCancelReturnsImmediatelyWhileInFlightBatchPersists(t *testing.T) {
	store := newTempStore(t)
	var startedOnce sync.Once
	started := make(chan struct{})
	release := make(chan struct{})

	fc := &fakeClient{fn: func(_ context.Context, lang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		startedOnce.Do(func() { close(started) })
		<-release
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			txt := "[" + lang + "] " + it.Text
			out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
		}
		return out, nil
	}}

	svc := New(store, fc, 1, 2*time.Second, discardLogger())
	reqCtx, cancelReq := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		_, _, err := svc.Translate(reqCtx, "es", []InputItem{
			{ID: "1", Text: "one"},
			{ID: "2", Text: "two"},
		})
		done <- err
	}()

	<-started
	cancelReq()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Translate blocked despite caller context cancellation")
	}

	close(release)
	svc.Wait()

	if fc.calls.Load() != 2 {
		t.Fatalf("expected background batching to finish all 2 calls, got %d", fc.calls.Load())
	}

	res, stats, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "1", Text: "one"},
		{ID: "2", Text: "two"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.CacheHits != 2 || stats.CacheMisses != 0 || !res[0].Cached || !res[1].Cached {
		t.Fatalf("expected persisted cache hits after background finish, stats=%+v res=%+v", stats, res)
	}
}

func TestServiceShutdownCancelsPendingChunksAndDrainsWithWait(t *testing.T) {
	store := newTempStore(t)
	serviceCtx, cancelSvc := context.WithCancel(context.Background())
	defer cancelSvc()

	var fc *fakeClient
	fc = &fakeClient{fn: func(_ context.Context, lang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		if fc.calls.Load() == 1 {
			cancelSvc()
		}
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			txt := "[" + lang + "] " + it.Text
			out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
		}
		return out, nil
	}}

	svc := New(store, fc, 1, 2*time.Second, discardLogger()).WithLifecycleContext(serviceCtx)
	_, _, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "1", Text: "one"},
		{ID: "2", Text: "two"},
	})
	if !errors.Is(err, client.ErrUnavailable) || !errors.Is(err, context.Canceled) {
		t.Fatalf("got err=%v, want wrapped ErrUnavailable + context.Canceled", err)
	}
	svc.Wait()
	if fc.calls.Load() != 1 {
		t.Fatalf("expected pending chunk to be aborted after service shutdown, got calls=%d", fc.calls.Load())
	}
}
