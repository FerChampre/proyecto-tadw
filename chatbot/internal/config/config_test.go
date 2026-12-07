package config

import (
	"testing"
	"time"
)

func lookupFromMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := LoadFromLookup(lookupFromMap(map[string]string{}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 8000 ||
		cfg.CatalogAPIURL != "http://catalog-api:8000" ||
		cfg.CatalogAPITimeout != 5*time.Second ||
		cfg.RecommenderURL != "http://recommender:8000" ||
		cfg.RecommenderTimeout != 5*time.Second ||
		cfg.LLMAdapterURL != "http://llm-adapter:8000" ||
		cfg.LLMAdapterTimeout != 22*time.Second ||
		cfg.RetryMaxBackoff != 30*time.Second {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestOverrides(t *testing.T) {
	cfg, err := LoadFromLookup(lookupFromMap(map[string]string{
		"PORT":                  "9090",
		"CATALOG_API_URL":       "http://127.0.0.1:8001/",
		"CATALOG_API_TIMEOUT_S": "3",
		"RECOMMENDER_URL":       "http://127.0.0.1:8002",
		"RECOMMENDER_TIMEOUT_S": "4",
		"LLM_ADAPTER_URL":       "http://127.0.0.1:8003",
		"LLM_ADAPTER_TIMEOUT_S": "20",
		"RETRY_MAX_BACKOFF_S":   "15",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 9090 || cfg.CatalogAPIURL != "http://127.0.0.1:8001" || cfg.LLMAdapterTimeout != 20*time.Second {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
}

func TestInvalidConfig(t *testing.T) {
	cases := []map[string]string{
		{"PORT": "0"},
		{"PORT": "70000"},
		{"CATALOG_API_URL": "ftp://catalog"},
		{"RECOMMENDER_URL": "not-a-url"},
		{"LLM_ADAPTER_TIMEOUT_S": "-1"},
	}
	for _, env := range cases {
		if _, err := LoadFromLookup(lookupFromMap(env)); err == nil {
			t.Fatalf("expected error for %v", env)
		}
	}
}
