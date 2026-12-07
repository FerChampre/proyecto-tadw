package config

import (
	"strings"
	"testing"
	"time"
)

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := env[name]
		return value, ok
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := LoadFromLookup(lookupFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Provider:         ProviderOpenAI,
		BaseURL:          "http://ollama:11434/v1",
		Model:            defaultModel,
		TranslationModel: defaultModel,
		Timeout:          60 * time.Second,
		BatchSize:        20,
		ItemsPerCall:     5,
		MaxConcurrency:   4,
		RetryMaxBackoff:  30 * time.Second,
	}
	if cfg != want {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
}

func TestValoresDelEntorno(t *testing.T) {
	cfg, err := LoadFromLookup(lookupFrom(map[string]string{
		"LLM_PROVIDER":        "fake",
		"LLM_TIMEOUT_S":       " 15 ",
		"LLM_BATCH_SIZE":      "100",
		"LLM_ITEMS_PER_CALL":  "1",
		"LLM_MAX_CONCURRENCY": "4",
		"RETRY_MAX_BACKOFF_S": "5",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != ProviderFake || cfg.Timeout != 15*time.Second || cfg.BatchSize != 100 ||
		cfg.ItemsPerCall != 1 || cfg.MaxConcurrency != 4 || cfg.RetryMaxBackoff != 5*time.Second {
		t.Fatalf("got %+v", cfg)
	}
}

func TestS2_ConfiguracionInvalidaNombraLaVariable(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"proveedor desconocido", map[string]string{"LLM_PROVIDER": "openai"}, "LLM_PROVIDER"},
		{"proveedor vacío", map[string]string{"LLM_PROVIDER": " "}, "LLM_PROVIDER"},
		{"url vacía", map[string]string{"LLM_BASE_URL": ""}, "LLM_BASE_URL"},
		{"url sin esquema", map[string]string{"LLM_BASE_URL": "ollama:11434/v1"}, "LLM_BASE_URL"},
		{"url ftp", map[string]string{"LLM_BASE_URL": "ftp://ollama/v1"}, "LLM_BASE_URL"},
		{"modelo vacío", map[string]string{"LLM_MODEL": ""}, "LLM_MODEL"},
		{"modelo traducción vacío", map[string]string{"LLM_TRANSLATION_MODEL": "  "}, "LLM_TRANSLATION_MODEL"},
		{"timeout cero", map[string]string{"LLM_TIMEOUT_S": "0"}, "LLM_TIMEOUT_S"},
		{"lote cero", map[string]string{"LLM_BATCH_SIZE": "0"}, "LLM_BATCH_SIZE"},
		{"lote negativo", map[string]string{"LLM_BATCH_SIZE": "-3"}, "LLM_BATCH_SIZE"},
		{"lote no numérico", map[string]string{"LLM_BATCH_SIZE": "veinte"}, "LLM_BATCH_SIZE"},
		{"ítems por llamada cero", map[string]string{"LLM_ITEMS_PER_CALL": "0"}, "LLM_ITEMS_PER_CALL"},
		{"concurrencia decimal", map[string]string{"LLM_MAX_CONCURRENCY": "1.5"}, "LLM_MAX_CONCURRENCY"},
		{"backoff cero", map[string]string{"RETRY_MAX_BACKOFF_S": "0"}, "RETRY_MAX_BACKOFF_S"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadFromLookup(lookupFrom(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mención de %s", err, tc.want)
			}
		})
	}
}

func TestFakeNoValidaLaURL(t *testing.T) {
	// fake no habla con ningún modelo: la URL no importa.
	_, err := LoadFromLookup(lookupFrom(map[string]string{"LLM_PROVIDER": "fake", "LLM_BASE_URL": "x"}))
	if err != nil {
		t.Fatal(err)
	}
}

func TestTranslationModelFallbackYOverride(t *testing.T) {
	cfg, err := LoadFromLookup(lookupFrom(map[string]string{"LLM_MODEL": "llama3.2:1b"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TranslationModel != "llama3.2:1b" {
		t.Fatalf("got %q, want llama3.2:1b", cfg.TranslationModel)
	}

	cfg, err = LoadFromLookup(lookupFrom(map[string]string{
		"LLM_MODEL":             "qwen2.5:0.5b",
		"LLM_TRANSLATION_MODEL": "gemma3:1b",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "qwen2.5:0.5b" || cfg.TranslationModel != "gemma3:1b" {
		t.Fatalf("got model=%q translation_model=%q", cfg.Model, cfg.TranslationModel)
	}
}
