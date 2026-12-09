package cache

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestComputeKeyDeterminism(t *testing.T) {
	k1 := ComputeKey("es", "  Hello world  ", []string{"Matrix", "Keanu Reeves", "Matrix", "  "})
	k2 := ComputeKey("es", "Hello world", []string{"Keanu Reeves", "Matrix"})
	k3 := ComputeKey("pt", "Hello world", []string{"Keanu Reeves", "Matrix"})

	if k1 != k2 {
		t.Fatalf("expected identical key regardless of term order/duplicates/whitespace: %s != %s", k1, k2)
	}
	if k1 == k3 {
		t.Fatalf("expected different key for different target_lang")
	}
}

func TestSQLitePersistenceAcrossReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sub", "translations.db")
	store, err := OpenSQLite(dbPath, 100, discardLogger())
	if err != nil {
		t.Fatal(err)
	}

	key := ComputeKey("es", "A great movie", []string{"The Godfather"})
	if err := store.PutMany(context.Background(), "es", map[string]string{key: "Una gran película"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenSQLite(dbPath, 100, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	got, err := reopened.GetMany(context.Background(), []string{key, "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if got[key] != "Una gran película" || len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestSQLiteLRUEviction(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "lru.db")
	store, err := OpenSQLite(dbPath, 2, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Unix(1700000000, 0).UTC()
	store.nowFn = func() time.Time {
		now = now.Add(time.Second)
		return now
	}

	if err := store.PutMany(context.Background(), "es", map[string]string{"k1": "uno"}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutMany(context.Background(), "es", map[string]string{"k2": "dos"}); err != nil {
		t.Fatal(err)
	}
	// Accedemos k1 para hacerlo más reciente que k2.
	if got, err := store.GetMany(context.Background(), []string{"k1"}); err != nil || got["k1"] != "uno" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	// Al insertar k3 con maxEntries=2, debe expulsar k2 (menos recientemente usada).
	if err := store.PutMany(context.Background(), "es", map[string]string{"k3": "tres"}); err != nil {
		t.Fatal(err)
	}

	got, err := store.GetMany(context.Background(), []string{"k1", "k2", "k3"})
	if err != nil {
		t.Fatal(err)
	}
	if got["k1"] != "uno" || got["k3"] != "tres" || got["k2"] != "" {
		t.Fatalf("unexpected LRU result: %+v", got)
	}
}
