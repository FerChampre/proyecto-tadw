package logging

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestJSONLogContract(t *testing.T) {
	var buf bytes.Buffer
	logger := New(&buf)
	logger.Info("chatbot started", "port", 8000)

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid JSON log: %v (%s)", err, buf.String())
	}
	if entry["service"] != "chatbot" || entry["level"] != "info" || entry["msg"] != "chatbot started" {
		t.Fatalf("unexpected log fields: %v", entry)
	}
	if ts, ok := entry["ts"].(string); !ok || ts == "" {
		t.Fatalf("missing ts field: %v", entry)
	}
}
