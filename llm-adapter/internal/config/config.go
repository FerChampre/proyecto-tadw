// Package config lee y valida la configuración del servicio (spec §2, plan §4.1).
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Port es fijo para todos los servicios (03 §4).
const Port = 8000

// Proveedores posibles de LLM_PROVIDER (spec §5).
const (
	ProviderOpenAI = "openai_compatible"
	ProviderFake   = "fake"
)

const (
	defaultProvider         = ProviderOpenAI
	defaultBaseURL          = "http://ollama:11434/v1"
	defaultModel            = "qwen2.5:0.5b"
	defaultTimeoutS         = 60
	defaultBatchSize        = 20
	defaultItemsPerCall     = 5
	defaultMaxConcurrency   = 4
	defaultRetryMaxBackoffS = 30

	defaultRemoteModel      = "gemini-3.5-flash-lite"
	defaultRemoteBaseURL    = "https://generativelanguage.googleapis.com/v1beta"
	defaultRemoteTimeoutS   = 20
	defaultRemoteDailyLimit = 500
	defaultRemoteRPM        = 15
)

// Config es la configuración ya validada.
type Config struct {
	Provider         string
	BaseURL          string
	Model            string
	TranslationModel string
	Timeout          time.Duration
	BatchSize        int
	ItemsPerCall     int
	MaxConcurrency   int
	RetryMaxBackoff  time.Duration

	// Modelo remoto (Gemini) que se llama primero; el local queda de respaldo. Está
	// apagado si RemoteAPIKey está vacía o si Provider es fake: ver RemoteEnabled.
	RemoteAPIKey     string
	RemoteModel      string
	RemoteBaseURL    string
	RemoteTimeout    time.Duration
	RemoteDailyLimit int
	RemoteRPM        int
}

// RemoteEnabled dice si hay que usar el modelo remoto: solo con el proveedor real y
// con una key.
func (c Config) RemoteEnabled() bool {
	return c.Provider == ProviderOpenAI && c.RemoteAPIKey != ""
}

// Load lee la configuración de las variables de entorno del proceso.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup lee y valida la configuración con una función de búsqueda propia.
//
// Una variable que no está definida toma su valor por defecto; una definida pero vacía
// es un error, para que un valor olvidado en el compose no pase desapercibido.
func LoadFromLookup(lookup func(string) (string, bool)) (Config, error) {
	var cfg Config
	var err error

	if cfg.Provider, err = stringValue(lookup, "LLM_PROVIDER", defaultProvider); err != nil {
		return Config{}, err
	}
	if cfg.Provider != ProviderOpenAI && cfg.Provider != ProviderFake {
		return Config{}, fmt.Errorf("LLM_PROVIDER: valor desconocido %q (se espera %q o %q)",
			cfg.Provider, ProviderOpenAI, ProviderFake)
	}

	if cfg.BaseURL, err = stringValue(lookup, "LLM_BASE_URL", defaultBaseURL); err != nil {
		return Config{}, err
	}
	if cfg.Model, err = stringValue(lookup, "LLM_MODEL", defaultModel); err != nil {
		return Config{}, err
	}
	if cfg.TranslationModel, err = stringValue(lookup, "LLM_TRANSLATION_MODEL", cfg.Model); err != nil {
		return Config{}, err
	}
	if cfg.Provider == ProviderOpenAI {
		if err := validateBaseURL(cfg.BaseURL); err != nil {
			return Config{}, err
		}
	}

	timeoutS, err := positiveInt(lookup, "LLM_TIMEOUT_S", defaultTimeoutS)
	if err != nil {
		return Config{}, err
	}
	cfg.Timeout = time.Duration(timeoutS) * time.Second

	if cfg.BatchSize, err = positiveInt(lookup, "LLM_BATCH_SIZE", defaultBatchSize); err != nil {
		return Config{}, err
	}
	if cfg.ItemsPerCall, err = positiveInt(lookup, "LLM_ITEMS_PER_CALL", defaultItemsPerCall); err != nil {
		return Config{}, err
	}
	if cfg.MaxConcurrency, err = positiveInt(lookup, "LLM_MAX_CONCURRENCY", defaultMaxConcurrency); err != nil {
		return Config{}, err
	}

	backoffS, err := positiveInt(lookup, "RETRY_MAX_BACKOFF_S", defaultRetryMaxBackoffS)
	if err != nil {
		return Config{}, err
	}
	cfg.RetryMaxBackoff = time.Duration(backoffS) * time.Second

	// LLM_REMOTE_API_KEY es la excepción a la regla de las variables vacías: sin definir
	// o vacía significa "remoto apagado", así el compose puede pasarla siempre.
	if raw, ok := lookup("LLM_REMOTE_API_KEY"); ok {
		cfg.RemoteAPIKey = strings.TrimSpace(raw)
	}
	if cfg.RemoteModel, err = stringValue(lookup, "LLM_REMOTE_MODEL", defaultRemoteModel); err != nil {
		return Config{}, err
	}
	if cfg.RemoteBaseURL, err = stringValue(lookup, "LLM_REMOTE_BASE_URL", defaultRemoteBaseURL); err != nil {
		return Config{}, err
	}
	if cfg.RemoteEnabled() {
		if err := validateURL("LLM_REMOTE_BASE_URL", cfg.RemoteBaseURL); err != nil {
			return Config{}, err
		}
	}
	remoteTimeoutS, err := positiveInt(lookup, "LLM_REMOTE_TIMEOUT_S", defaultRemoteTimeoutS)
	if err != nil {
		return Config{}, err
	}
	cfg.RemoteTimeout = time.Duration(remoteTimeoutS) * time.Second
	if cfg.RemoteDailyLimit, err = positiveInt(lookup, "LLM_REMOTE_DAILY_LIMIT", defaultRemoteDailyLimit); err != nil {
		return Config{}, err
	}
	if cfg.RemoteRPM, err = positiveInt(lookup, "LLM_REMOTE_RPM", defaultRemoteRPM); err != nil {
		return Config{}, err
	}

	return cfg, nil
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

func validateBaseURL(raw string) error { return validateURL("LLM_BASE_URL", raw) }

func validateURL(name, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%s: debe ser una URL http(s) con host (%q)", name, raw)
	}
	return nil
}
