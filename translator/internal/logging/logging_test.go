package logging

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestJSONLogFormat(t *testing.T) {
	var buf bytes.Buffer
	logger := New(&buf)
	logger.Warn("cache degraded", "err", "disk full")

	line := strings.TrimSpace(buf.String())
	if strings.Contains(line, "\n") {
		t.Fatalf("expected single line JSON, got %q", line)
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatalf("invalid JSON %q: %v", line, err)
	}
	if entry["service"] != ServiceName || entry["level"] != "warn" || entry["msg"] != "cache degraded" {
		t.Fatalf("unexpected log entry: %+v", entry)
	}
	ts, _ := entry["ts"].(string)
	if !strings.HasSuffix(ts, "Z") {
		t.Fatalf("expected UTC ts with Z, got %q", ts)
	}
}
