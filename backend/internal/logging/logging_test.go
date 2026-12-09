package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLoggerOutputsContractJSON(t *testing.T) {
	var buf bytes.Buffer
	logger := NewWithLevel(&buf, slog.LevelDebug)

	logger.Info("service started", "port", 8000)

	line := strings.TrimSpace(buf.String())
	if line == "" || strings.Contains(line, "\n") {
		t.Fatalf("expected single JSON line, got %q", buf.String())
	}

	var decoded map[string]any
	if err := json.Unmarshal([]byte(line), &decoded); err != nil {
		t.Fatalf("expected valid JSON, got %v", err)
	}

	if decoded["service"] != "backend" {
		t.Fatalf("expected service=backend, got %v", decoded["service"])
	}
	if decoded["level"] != "info" {
		t.Fatalf("expected lowercase level=info, got %v", decoded["level"])
	}
	if decoded["msg"] != "service started" {
		t.Fatalf("expected msg='service started', got %v", decoded["msg"])
	}
	tsRaw, ok := decoded["ts"].(string)
	if !ok {
		t.Fatalf("expected ts string, got %T", decoded["ts"])
	}
	if _, err := time.Parse(time.RFC3339, tsRaw); err != nil {
		t.Fatalf("expected RFC3339 ts, got %q (%v)", tsRaw, err)
	}
}
