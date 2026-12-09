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

func TestFailedBatchReturnsResolvedItemsAndMarksRestUnavailable(t *testing.T) {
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
	partial, partialStats, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "1", Text: "one"},
		{ID: "2", Text: "two"},
		{ID: "3", Text: "three"},
	})
	if err != nil {
		t.Fatalf("expected partial result without error, got %v", err)
	}
	if partial[0].Text == nil || *partial[0].Text != "[es] one" || partial[0].Error != nil ||
		partial[1].Text == nil || *partial[1].Text != "[es] two" || partial[1].Error != nil {
		t.Fatalf("expected first chunk translated, got %+v %+v", partial[0], partial[1])
	}
	if partial[2].Text != nil || partial[2].Error == nil || *partial[2].Error != ErrorUnavailable || partial[2].Cached {
		t.Fatalf("expected third item unavailable, got %+v", partial[2])
	}
	if partialStats.Failed != 1 || partialStats.Invalid != 0 {
		t.Fatalf("expected Failed=1 Invalid=0, got %+v", partialStats)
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
	res, _, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "1", Text: "one"},
		{ID: "2", Text: "two"},
	})
	if err != nil {
		t.Fatalf("expected partial result after shutdown, got err=%v", err)
	}
	if res[0].Text == nil || *res[0].Text != "[es] one" {
		t.Fatalf("expected first chunk translated before shutdown, got %+v", res[0])
	}
	if res[1].Text != nil || res[1].Error == nil || *res[1].Error != ErrorUnavailable {
		t.Fatalf("expected pending chunk unavailable after shutdown, got %+v", res[1])
	}

	// Sin nada resuelto, el apagado sigue siendo un error del pedido (ErrUnavailable + context.Canceled).
	_, _, err = svc.Translate(context.Background(), "es", []InputItem{{ID: "3", Text: "three"}})
	if !errors.Is(err, client.ErrUnavailable) || !errors.Is(err, context.Canceled) {
		t.Fatalf("got err=%v, want wrapped ErrUnavailable + context.Canceled", err)
	}
	svc.Wait()
	if fc.calls.Load() != 1 {
		t.Fatalf("expected pending chunk to be aborted after service shutdown, got calls=%d", fc.calls.Load())
	}
}

func TestCachedItemSurvivesAdapterOutage(t *testing.T) {
	store := newTempStore(t)
	var down atomic.Bool
	fc := &fakeClient{fn: func(_ context.Context, lang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		if down.Load() {
			return nil, fmt.Errorf("%w: adapter down", client.ErrUnavailable)
		}
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			txt := "[" + lang + "] " + it.Text
			out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
		}
		return out, nil
	}}
	svc := New(store, fc, 20, time.Second, discardLogger())

	if _, _, err := svc.Translate(context.Background(), "es", []InputItem{{ID: "a", Text: "cached text"}}); err != nil {
		t.Fatal(err)
	}

	down.Store(true)
	res, stats, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "a", Text: "cached text"},
		{ID: "b", Text: "new text"},
	})
	if err != nil {
		t.Fatalf("expected 200-style partial result, got err=%v", err)
	}
	if !res[0].Cached || res[0].Text == nil || *res[0].Text != "[es] cached text" || res[0].Error != nil {
		t.Fatalf("expected cached item intact, got %+v", res[0])
	}
	if res[1].Text != nil || res[1].Cached || res[1].Error == nil || *res[1].Error != ErrorUnavailable {
		t.Fatalf("expected new item unavailable, got %+v", res[1])
	}
	if stats.CacheHits != 1 || stats.CacheMisses != 1 || stats.Failed != 1 {
		t.Fatalf("unexpected stats %+v", stats)
	}

	// Nada en caché y adaptador caído: el pedido entero falla como antes (503 en el router).
	_, _, err = svc.Translate(context.Background(), "es", []InputItem{{ID: "c", Text: "another new text"}})
	if !errors.Is(err, client.ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable when nothing resolved", err)
	}
}

func TestConfigRejectionWithCachedItemMarksInternalError(t *testing.T) {
	store := newTempStore(t)
	var reject atomic.Bool
	fc := &fakeClient{fn: func(_ context.Context, lang string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		if reject.Load() {
			return nil, fmt.Errorf("%w: bad model", client.ErrConfig)
		}
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			txt := "[" + lang + "] " + it.Text
			out[i] = client.TranslateResult{ID: it.ID, Text: &txt}
		}
		return out, nil
	}}
	svc := New(store, fc, 20, time.Second, discardLogger())
	if _, _, err := svc.Translate(context.Background(), "es", []InputItem{{ID: "a", Text: "cached"}}); err != nil {
		t.Fatal(err)
	}

	reject.Store(true)
	res, stats, err := svc.Translate(context.Background(), "es", []InputItem{
		{ID: "a", Text: "cached"},
		{ID: "b", Text: "rejected"},
	})
	if err != nil {
		t.Fatalf("expected partial result, got %v", err)
	}
	if res[1].Error == nil || *res[1].Error != ErrorInternal || res[1].Text != nil {
		t.Fatalf("expected internal_error item, got %+v", res[1])
	}
	if stats.Failed != 1 {
		t.Fatalf("expected Failed=1, got %+v", stats)
	}

	_, _, err = svc.Translate(context.Background(), "es", []InputItem{{ID: "c", Text: "rejected too"}})
	if !errors.Is(err, client.ErrConfig) {
		t.Fatalf("got %v, want ErrConfig when nothing resolved", err)
	}
}

func TestAllInvalidOutputStillReturnsItems(t *testing.T) {
	fc := &fakeClient{fn: func(_ context.Context, _ string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		out := make([]client.TranslateResult, len(items))
		for i, it := range items {
			code := "invalid_output"
			out[i] = client.TranslateResult{ID: it.ID, Error: &code}
		}
		return out, nil
	}}
	svc := New(newTempStore(t), fc, 20, time.Second, discardLogger())
	res, stats, err := svc.Translate(context.Background(), "es", []InputItem{{ID: "a", Text: "x"}, {ID: "b", Text: "y"}})
	if err != nil {
		t.Fatalf("invalid_output must not turn into a request error, got %v", err)
	}
	if stats.Invalid != 2 || stats.Failed != 0 || res[0].Error == nil || *res[0].Error != ErrorInvalidOutput {
		t.Fatalf("unexpected result %+v stats %+v", res, stats)
	}
}

func TestSingleflightWaiterGetsPerItemErrorWhenBatchFails(t *testing.T) {
	store := newTempStore(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	fc := &fakeClient{fn: func(_ context.Context, _ string, items []client.TranslateItem) ([]client.TranslateResult, error) {
		once.Do(func() { close(started) })
		<-release
		return nil, fmt.Errorf("%w: timeout", client.ErrUnavailable)
	}}
	svc := New(store, fc, 20, time.Second, discardLogger())

	// Primer pedido: dispara el lote del texto compartido.
	firstDone := make(chan error, 1)
	go func() {
		_, _, err := svc.Translate(context.Background(), "es", []InputItem{{ID: "1", Text: "shared"}})
		firstDone <- err
	}()
	<-started

	// Segundo pedido: tiene un texto en caché y espera el compartido por singleflight.
	if err := store.PutMany(context.Background(), "es", map[string]string{
		cache.ComputeKey("es", "cached", cache.NormalizePreserveTerms(nil)): "en caché",
	}); err != nil {
		t.Fatal(err)
	}
	secondDone := make(chan struct {
		res []OutputItem
		err error
	}, 1)
	go func() {
		res, _, err := svc.Translate(context.Background(), "es", []InputItem{{ID: "a", Text: "cached"}, {ID: "b", Text: "shared"}})
		secondDone <- struct {
			res []OutputItem
			err error
		}{res, err}
	}()
	// Sin un punto de sincronización observable, se da margen para que el segundo pedido quede esperando.
	time.Sleep(100 * time.Millisecond)
	close(release)

	if err := <-firstDone; !errors.Is(err, client.ErrUnavailable) {
		t.Fatalf("first request (nothing resolved) want ErrUnavailable, got %v", err)
	}
	second := <-secondDone
	if second.err != nil {
		t.Fatalf("second request want partial result, got %v", second.err)
	}
	if second.res[0].Text == nil || *second.res[0].Text != "en caché" || second.res[1].Error == nil || *second.res[1].Error != ErrorUnavailable {
		t.Fatalf("unexpected second result %+v", second.res)
	}
	if fc.calls.Load() != 1 {
		t.Fatalf("expected a single shared call to llm-adapter, got %d", fc.calls.Load())
	}
	svc.Wait()
}
