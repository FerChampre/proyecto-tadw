package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config contiene la configuración de ejecución del microservicio chatbot.
type Config struct {
	Port               int
	CatalogAPIURL      string
	CatalogAPITimeout  time.Duration
	RecommenderURL     string
	RecommenderTimeout time.Duration
	LLMAdapterURL      string
	LLMAdapterTimeout  time.Duration
	RetryMaxBackoff    time.Duration
}

// Load lee la configuración desde las variables de entorno del proceso.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup permite inyectar variables en tests sin mutar el entorno global.
func LoadFromLookup(lookup func(string) (string, bool)) (Config, error) {
	port, err := parsePositiveInt(lookup, "PORT", 8000)
	if err != nil {
		return Config{}, err
	}
	if port > 65535 {
		return Config{}, fmt.Errorf("PORT must be <= 65535")
	}

	catalogURL, err := parseHTTPURL(lookup, "CATALOG_API_URL", "http://catalog-api:8000")
	if err != nil {
		return Config{}, err
	}
	catalogTimeout, err := parsePositiveSeconds(lookup, "CATALOG_API_TIMEOUT_S", 5)
	if err != nil {
		return Config{}, err
	}

	recommenderURL, err := parseHTTPURL(lookup, "RECOMMENDER_URL", "http://recommender:8000")
	if err != nil {
		return Config{}, err
	}
	recommenderTimeout, err := parsePositiveSeconds(lookup, "RECOMMENDER_TIMEOUT_S", 5)
	if err != nil {
		return Config{}, err
	}

	llmURL, err := parseHTTPURL(lookup, "LLM_ADAPTER_URL", "http://llm-adapter:8000")
	if err != nil {
		return Config{}, err
	}
	llmTimeout, err := parsePositiveSeconds(lookup, "LLM_ADAPTER_TIMEOUT_S", 22)
	if err != nil {
		return Config{}, err
	}

	retryMaxBackoff, err := parsePositiveSeconds(lookup, "RETRY_MAX_BACKOFF_S", 30)
	if err != nil {
		return Config{}, err
	}

	return Config{
		Port:               port,
		CatalogAPIURL:      catalogURL,
		CatalogAPITimeout:  catalogTimeout,
		RecommenderURL:     recommenderURL,
		RecommenderTimeout: recommenderTimeout,
		LLMAdapterURL:      llmURL,
		LLMAdapterTimeout:  llmTimeout,
		RetryMaxBackoff:    retryMaxBackoff,
	}, nil
}

func parsePositiveInt(lookup func(string) (string, bool), key string, fallback int) (int, error) {
	raw, ok := lookup(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return v, nil
}

func parsePositiveSeconds(lookup func(string) (string, bool), key string, fallback int) (time.Duration, error) {
	sec, err := parsePositiveInt(lookup, key, fallback)
	if err != nil {
		return 0, err
	}
	return time.Duration(sec) * time.Second, nil
}

func parseHTTPURL(lookup func(string) (string, bool), key, fallback string) (string, error) {
	raw, ok := lookup(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	clean := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(clean)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("%s must be a valid http/https URL", key)
	}
	return clean, nil
}
