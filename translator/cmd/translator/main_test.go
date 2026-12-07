package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func lookupMap(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func TestInvalidConfigExits1(t *testing.T) {
	out := &syncBuf{}
	code := run(context.Background(), lookupMap(map[string]string{"CACHE_MAX_ENTRIES": "0"}), out, "127.0.0.1:0")
	if code != 1 {
		t.Fatalf("code=%d, want 1", code)
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &entry); err != nil {
		t.Fatalf("expected JSON log, got %q: %v", out.String(), err)
	}
	if entry["level"] != "error" || entry["service"] != "translator" || !strings.Contains(entry["err"].(string), "CACHE_MAX_ENTRIES") {
		t.Fatalf("unexpected log %v", entry)
	}
}

func TestRunStartsAndStopsCleanly(t *testing.T) {
	out := &syncBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, lookupMap(map[string]string{
			"CACHE_DB_PATH": filepath.Join(t.TempDir(), "translations.db"),
		}), out, "127.0.0.1:0")
	}()

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "translator escuchando") {
		if time.Now().After(deadline) {
			t.Fatalf("did not start: %s", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("code=%d, want 0 (%s)", code, out.String())
	}
}

func TestRunHTTPServerErrorShutsDownCleanly(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	out := &syncBuf{}
	code := run(context.Background(), lookupMap(map[string]string{
		"CACHE_DB_PATH": filepath.Join(t.TempDir(), "translations.db"),
	}), out, ln.Addr().String())
	if code != 1 {
		t.Fatalf("code=%d, want 1 (%s)", code, out.String())
	}
	logs := out.String()
	if !strings.Contains(logs, "el servidor HTTP falló") || !strings.Contains(logs, "translator detenido") {
		t.Fatalf("expected server failure and clean stop logs, got: %s", logs)
	}
}
