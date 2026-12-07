package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPort                = 8000
	defaultLLMAdapterURL       = "http://llm-adapter:8000"
	defaultLLMAdapterTimeoutS  = 60
	defaultLLMBatchSize        = 20
	defaultTranslationMaxItems = 100
	defaultCacheDBPath         = "/data/cache/translations.db"
	defaultCacheMaxEntries     = 50000
	defaultRetryMaxBackoffS    = 30
)

// Config contiene la configuración validada del microservicio translator.
type Config struct {
	Port                int
	LLMAdapterURL       string
	LLMAdapterTimeout   time.Duration
	LLMBatchSize        int
	TranslationMaxItems int
	CacheDBPath         string
	CacheMaxEntries     int
	RetryMaxBackoff     time.Duration
}

// Load lee la configuración desde las variables de entorno del proceso.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup lee y valida la configuración usando una función lookup inyectable.
func LoadFromLookup(lookup func(string) (string, bool)) (Config, error) {
	port, err := PortFromLookup(lookup)
	if err != nil {
		return Config{}, err
	}

	llmAdapterURL, err := stringValue(lookup, "LLM_ADAPTER_URL", defaultLLMAdapterURL)
	if err != nil {
		return Config{}, err
	}
	if err := validateHTTPURL("LLM_ADAPTER_URL", llmAdapterURL); err != nil {
		return Config{}, err
	}

	llmTimeoutS, err := positiveInt(lookup, "LLM_ADAPTER_TIMEOUT_S", defaultLLMAdapterTimeoutS)
	if err != nil {
		return Config{}, err
	}
	llmBatchSize, err := positiveInt(lookup, "LLM_BATCH_SIZE", defaultLLMBatchSize)
	if err != nil {
		return Config{}, err
	}
	maxItems, err := positiveInt(lookup, "TRANSLATION_MAX_ITEMS", defaultTranslationMaxItems)
	if err != nil {
		return Config{}, err
	}

	cacheDBPath, err := stringValue(lookup, "CACHE_DB_PATH", defaultCacheDBPath)
	if err != nil {
		return Config{}, err
	}

	cacheMaxEntries, err := positiveInt(lookup, "CACHE_MAX_ENTRIES", defaultCacheMaxEntries)
	if err != nil {
		return Config{}, err
	}

	backoffS, err := positiveInt(lookup, "RETRY_MAX_BACKOFF_S", defaultRetryMaxBackoffS)
	if err != nil {
		return Config{}, err
	}

	return Config{
		Port:                port,
		LLMAdapterURL:       strings.TrimRight(llmAdapterURL, "/"),
		LLMAdapterTimeout:   time.Duration(llmTimeoutS) * time.Second,
		LLMBatchSize:        llmBatchSize,
		TranslationMaxItems: maxItems,
		CacheDBPath:         cacheDBPath,
		CacheMaxEntries:     cacheMaxEntries,
		RetryMaxBackoff:     time.Duration(backoffS) * time.Second,
	}, nil
}

// PortFromEnv lee PORT del entorno para el comando -healthcheck.
func PortFromEnv() (int, error) {
	return PortFromLookup(os.LookupEnv)
}

// PortFromLookup lee y valida PORT entre 1 y 65535.
func PortFromLookup(lookup func(string) (string, bool)) (int, error) {
	port, err := positiveInt(lookup, "PORT", defaultPort)
	if err != nil {
		return 0, err
	}
	if port > 65535 {
		return 0, fmt.Errorf("PORT: debe estar entre 1 y 65535 (%d)", port)
	}
	return port, nil
}

func stringValue(lookup func(string) (string, bool), name, fallback string) (string, error) {
	raw, ok := lookup(name)
	if !ok {
		return fallback, nil
	}
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("%s: está definida pero vacía", name)
	}
	return value, nil
}

func positiveInt(lookup func(string) (string, bool), name string, fallback int) (int, error) {
	raw, ok := lookup(name)
	if !ok {
		return fallback, nil
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value < 1 {
		return 0, fmt.Errorf("%s: debe ser un entero mayor o igual que 1 (%q)", name, raw)
	}
	return value, nil
}

func validateHTTPURL(name, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%s: debe ser una URL http(s) válida con host (%q)", name, raw)
	}
	return nil
}
