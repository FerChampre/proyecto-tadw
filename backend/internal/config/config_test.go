package config

import (
	"testing"
	"time"
)

func mapLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		val, ok := values[key]
		return val, ok
	}
}

func TestLoadFromLookupDefaults(t *testing.T) {
	cfg, err := LoadFromLookup(mapLookup(map[string]string{}))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if cfg.Port != 8000 {
		t.Fatalf("expected default port 8000, got %d", cfg.Port)
	}
	if cfg.RabbitMQURI != "amqp://app:app@rabbitmq:5672/" {
		t.Fatalf("unexpected RabbitMQURI: %s", cfg.RabbitMQURI)
	}
	if cfg.RabbitMQTimeout != 10*time.Second {
		t.Fatalf("unexpected RabbitMQTimeout: %v", cfg.RabbitMQTimeout)
	}
	if cfg.RetryMaxBackoff != 30*time.Second {
		t.Fatalf("unexpected RetryMaxBackoff: %v", cfg.RetryMaxBackoff)
	}
	if cfg.CatalogAPIURL != "http://catalog-api:8000" {
		t.Fatalf("unexpected CatalogAPIURL: %s", cfg.CatalogAPIURL)
	}
	if cfg.CatalogAPITimeout != 5*time.Second {
		t.Fatalf("unexpected CatalogAPITimeout: %v", cfg.CatalogAPITimeout)
	}
	if cfg.RecommenderURL != "http://recommender:8000" {
		t.Fatalf("unexpected RecommenderURL: %s", cfg.RecommenderURL)
	}
	if cfg.RecommenderTimeout != 2*time.Second {
		t.Fatalf("unexpected RecommenderTimeout: %v", cfg.RecommenderTimeout)
	}
	if cfg.AuditorURL != "http://auditor:8000" {
		t.Fatalf("unexpected AuditorURL: %s", cfg.AuditorURL)
	}
	if cfg.AuditorTimeout != 5*time.Second {
		t.Fatalf("unexpected AuditorTimeout: %v", cfg.AuditorTimeout)
	}
	if cfg.TranslatorURL != "http://translator:8000" {
		t.Fatalf("unexpected TranslatorURL: %s", cfg.TranslatorURL)
	}
	if cfg.TranslatorTimeout != 25*time.Second {
		t.Fatalf("unexpected TranslatorTimeout: %v", cfg.TranslatorTimeout)
	}
	if cfg.ChatbotURL != "http://chatbot:8000" {
		t.Fatalf("unexpected ChatbotURL: %s", cfg.ChatbotURL)
	}
	if cfg.ChatbotTimeout != 25*time.Second {
		t.Fatalf("unexpected ChatbotTimeout: %v", cfg.ChatbotTimeout)
	}
}

func TestLoadFromLookupOverridesAndTrimming(t *testing.T) {
	cfg, err := LoadFromLookup(mapLookup(map[string]string{
		"PORT":                  "9000",
		"RABBITMQ_URI":          "amqps://user:pass@mq.internal:5671/vhost",
		"RABBITMQ_TIMEOUT_S":    "15",
		"RETRY_MAX_BACKOFF_S":   "45",
		"CATALOG_API_URL":       "http://catalog.local:8001///",
		"CATALOG_API_TIMEOUT_S": "8",
		"RECOMMENDER_URL":       "https://rec.local:8443/",
		"RECOMMENDER_TIMEOUT_S": "3",
		"AUDITOR_URL":           "http://auditor.local:8002/",
		"AUDITOR_TIMEOUT_S":     "7",
		"TRANSLATOR_URL":        "http://translator.local:8003/",
		"TRANSLATOR_TIMEOUT_S":  "18",
		"CHATBOT_URL":           "http://chatbot.local:8004/",
		"CHATBOT_TIMEOUT_S":     "22",
	}))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if cfg.Port != 9000 {
		t.Fatalf("expected port 9000, got %d", cfg.Port)
	}
	if cfg.CatalogAPIURL != "http://catalog.local:8001" {
		t.Fatalf("expected trailing slash trimmed, got %s", cfg.CatalogAPIURL)
	}
	if cfg.RecommenderURL != "https://rec.local:8443" {
		t.Fatalf("expected trailing slash trimmed, got %s", cfg.RecommenderURL)
	}
	if cfg.AuditorURL != "http://auditor.local:8002" {
		t.Fatalf("expected trailing slash trimmed, got %s", cfg.AuditorURL)
	}
	if cfg.RecommenderTimeout != 3*time.Second {
		t.Fatalf("expected 3s timeout, got %v", cfg.RecommenderTimeout)
	}
	if cfg.TranslatorURL != "http://translator.local:8003" || cfg.TranslatorTimeout != 18*time.Second {
		t.Fatalf("unexpected translator config: %s, %v", cfg.TranslatorURL, cfg.TranslatorTimeout)
	}
	if cfg.ChatbotURL != "http://chatbot.local:8004" || cfg.ChatbotTimeout != 22*time.Second {
		t.Fatalf("unexpected chatbot config: %s, %v", cfg.ChatbotURL, cfg.ChatbotTimeout)
	}
}

func TestLoadFromLookupInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"invalid port zero", map[string]string{"PORT": "0"}},
		{"invalid port too high", map[string]string{"PORT": "70000"}},
		{"invalid port text", map[string]string{"PORT": "abc"}},
		{"invalid rabbit scheme", map[string]string{"RABBITMQ_URI": "http://rabbitmq:5672"}},
		{"missing rabbit host", map[string]string{"RABBITMQ_URI": "amqp:///vhost"}},
		{"negative timeout", map[string]string{"CATALOG_API_TIMEOUT_S": "-1"}},
		{"zero backoff", map[string]string{"RETRY_MAX_BACKOFF_S": "0"}},
		{"invalid catalog scheme", map[string]string{"CATALOG_API_URL": "ftp://catalog:8000"}},
		{"missing recommender host", map[string]string{"RECOMMENDER_URL": "http://"}},
		{"invalid auditor timeout", map[string]string{"AUDITOR_TIMEOUT_S": "not-an-int"}},
		{"invalid translator url", map[string]string{"TRANSLATOR_URL": "ftp://translator:8000"}},
		{"invalid translator timeout", map[string]string{"TRANSLATOR_TIMEOUT_S": "0"}},
		{"invalid chatbot url", map[string]string{"CHATBOT_URL": "ftp://chatbot:8000"}},
		{"invalid chatbot timeout", map[string]string{"CHATBOT_TIMEOUT_S": "0"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadFromLookup(mapLookup(tc.env)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
