package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestStructuredJSONFormat(t *testing.T) {
	var buf bytes.Buffer
	logger := NewWithLevel(&buf, slog.LevelDebug)

	logger.Debug("debug msg")
	logger.Info("info msg", "count", 3)
	logger.Warn("warn msg")
	logger.Error("error msg")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 log lines, got %d: %s", len(lines), buf.String())
	}

	expectedLevels := []string{"debug", "info", "warn", "error"}
	expectedMsgs := []string{"debug msg", "info msg", "warn msg", "error msg"}

	for idx, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line %d is invalid JSON: %v", idx, err)
		}
		if entry["service"] != "auditor" {
			t.Fatalf("line %d unexpected service: %v", idx, entry["service"])
		}
		if entry["level"] != expectedLevels[idx] {
			t.Fatalf("line %d expected level %q, got %v", idx, expectedLevels[idx], entry["level"])
		}
		if entry["msg"] != expectedMsgs[idx] {
			t.Fatalf("line %d expected msg %q, got %v", idx, expectedMsgs[idx], entry["msg"])
		}
		tsStr, ok := entry["ts"].(string)
		if !ok || !strings.HasSuffix(tsStr, "Z") {
			t.Fatalf("line %d invalid ts %v", idx, entry["ts"])
		}
		if _, err := time.Parse(time.RFC3339, tsStr); err != nil {
			t.Fatalf("line %d ts not RFC3339: %v", idx, err)
		}
	}
}
