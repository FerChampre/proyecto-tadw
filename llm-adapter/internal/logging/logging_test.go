package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestJSONLogFormat(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := NewWithLevel(&logBuffer, slog.LevelDebug)

	logger.Info("service started", "port", 8000)
	logger.Warn("retrying connection")
	logger.Error("query failed", "err", "timeout")
	logger.Debug("debug event")

	lines := strings.Split(strings.TrimSpace(logBuffer.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 JSON lines, got %d: %q", len(lines), logBuffer.String())
	}

	expectedLevels := []string{"info", "warn", "error", "debug"}
	expectedMsgs := []string{"service started", "retrying connection", "query failed", "debug event"}

	for lineIndex, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line %d is not valid JSON: %v", lineIndex, err)
		}

		timestampRaw, ok := entry["ts"].(string)
		if !ok || timestampRaw == "" {
			t.Fatalf("line %d missing ts string: %v", lineIndex, entry)
		}
		if _, err := time.Parse(time.RFC3339, timestampRaw); err != nil {
			t.Fatalf("line %d invalid ts RFC3339 %q: %v", lineIndex, timestampRaw, err)
		}
		if !strings.HasSuffix(timestampRaw, "Z") {
			t.Fatalf("line %d ts should be UTC with Z, got %q", lineIndex, timestampRaw)
		}

		if level, _ := entry["level"].(string); level != expectedLevels[lineIndex] {
			t.Fatalf("line %d expected level %q, got %v", lineIndex, expectedLevels[lineIndex], entry["level"])
		}
		if service, _ := entry["service"].(string); service != "llm-adapter" {
			t.Fatalf("line %d expected service llm-adapter, got %v", lineIndex, entry["service"])
		}
		if message, _ := entry["msg"].(string); message != expectedMsgs[lineIndex] {
			t.Fatalf("line %d expected msg %q, got %v", lineIndex, expectedMsgs[lineIndex], entry["msg"])
		}
	}
}
