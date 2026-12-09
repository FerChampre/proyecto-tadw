package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func lookup(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := env[name]
		return value, ok
	}
}

func TestS2_ConfiguracionInvalidaTerminaConCodigo1(t *testing.T) {
	out := &syncBuffer{}
	code := run(context.Background(), lookup(map[string]string{"LLM_ITEMS_PER_CALL": "0"}), out, "127.0.0.1:0")
	if code != 1 {
		t.Fatalf("código %d, want 1", code)
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &entry); err != nil {
		t.Fatalf("una línea JSON: %v (%q)", err, out.String())
	}
	if entry["level"] != "error" || !strings.Contains(entry["err"].(string), "LLM_ITEMS_PER_CALL") {
		t.Fatalf("log %v", entry)
	}
}

func TestS1_ArrancaYLogueaLaConfiguracion(t *testing.T) {
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	go func() { done <- run(ctx, lookup(map[string]string{"LLM_PROVIDER": "fake"}), out, "127.0.0.1:0") }()

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "escuchando") {
		if time.Now().After(deadline) {
			t.Fatalf("no arrancó: %s", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("código %d", code)
	}

	var entry map[string]any
	_ = json.Unmarshal([]byte(strings.SplitN(out.String(), "\n", 2)[0]), &entry)
	for _, key := range []string{"provider", "model", "translation_model", "batch_size", "items_per_call", "max_concurrency"} {
		if _, ok := entry[key]; !ok {
			t.Fatalf("el log de arranque no tiene %s: %v", key, entry)
		}
	}
	if entry["level"] != "info" || entry["provider"] != "fake" {
		t.Fatalf("log %v", entry)
	}
}
