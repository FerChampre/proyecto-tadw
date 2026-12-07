package config

import (
	"strings"
	"testing"
	"time"
)

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		val, ok := env[name]
		return val, ok
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := LoadFromLookup(lookupFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Port:                8000,
		LLMAdapterURL:       "http://llm-adapter:8000",
		LLMAdapterTimeout:   60 * time.Second,
		LLMBatchSize:        20,
		TranslationMaxItems: 100,
		CacheDBPath:         "/data/cache/translations.db",
		CacheMaxEntries:     50000,
		RetryMaxBackoff:     30 * time.Second,
	}
	if cfg != want {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
}

func TestOverrides(t *testing.T) {
	cfg, err := LoadFromLookup(lookupFrom(map[string]string{
		"PORT":                  "8090",
		"LLM_ADAPTER_URL":       "http://localhost:9000/",
		"LLM_ADAPTER_TIMEOUT_S": "45",
		"LLM_BATCH_SIZE":        "10",
		"TRANSLATION_MAX_ITEMS": "50",
		"CACHE_DB_PATH":         "/tmp/cache.db",
		"CACHE_MAX_ENTRIES":     "1000",
		"RETRY_MAX_BACKOFF_S":   "15",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8090 || cfg.LLMAdapterURL != "http://localhost:9000" ||
		cfg.LLMAdapterTimeout != 45*time.Second || cfg.LLMBatchSize != 10 ||
		cfg.TranslationMaxItems != 50 || cfg.CacheDBPath != "/tmp/cache.db" ||
		cfg.CacheMaxEntries != 1000 || cfg.RetryMaxBackoff != 15*time.Second {
		t.Fatalf("got %+v", cfg)
	}
}

func TestInvalidConfigMentionsVariable(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"port zero", map[string]string{"PORT": "0"}, "PORT"},
		{"port over 65535", map[string]string{"PORT": "70000"}, "PORT"},
		{"empty url", map[string]string{"LLM_ADAPTER_URL": "  "}, "LLM_ADAPTER_URL"},
		{"invalid url scheme", map[string]string{"LLM_ADAPTER_URL": "ftp://llm-adapter:8000"}, "LLM_ADAPTER_URL"},
		{"missing host", map[string]string{"LLM_ADAPTER_URL": "http://"}, "LLM_ADAPTER_URL"},
		{"zero timeout", map[string]string{"LLM_ADAPTER_TIMEOUT_S": "0"}, "LLM_ADAPTER_TIMEOUT_S"},
		{"negative batch", map[string]string{"LLM_BATCH_SIZE": "-1"}, "LLM_BATCH_SIZE"},
		{"zero max items", map[string]string{"TRANSLATION_MAX_ITEMS": "0"}, "TRANSLATION_MAX_ITEMS"},
		{"empty db path", map[string]string{"CACHE_DB_PATH": ""}, "CACHE_DB_PATH"},
		{"zero max entries", map[string]string{"CACHE_MAX_ENTRIES": "0"}, "CACHE_MAX_ENTRIES"},
		{"zero backoff", map[string]string{"RETRY_MAX_BACKOFF_S": "0"}, "RETRY_MAX_BACKOFF_S"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadFromLookup(lookupFrom(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want mention of %s", err, tc.want)
			}
		})
	}
}
