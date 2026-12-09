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
	defaultPort               = 8000
	defaultRabbitMQURI        = "amqp://app:app@rabbitmq:5672/"
	defaultRabbitMQTimeoutS   = 10
	defaultRetryMaxBackoffS   = 30
	defaultCatalogAPIURL      = "http://catalog-api:8000"
	defaultCatalogAPITimeoutS = 5
	defaultRecommenderURL     = "http://recommender:8000"
	defaultRecommenderTimeout = 2
	defaultAuditorURL         = "http://auditor:8000"
	defaultAuditorTimeoutS    = 5
	defaultTranslatorURL      = "http://translator:8000"
	defaultTranslatorTimeoutS = 25
	defaultChatbotURL         = "http://chatbot:8000"
	defaultChatbotTimeoutS    = 25
)

// Config holds runtime settings loaded from environment variables.
type Config struct {
	Port               int
	RabbitMQURI        string
	RabbitMQTimeout    time.Duration
	RetryMaxBackoff    time.Duration
	CatalogAPIURL      string
	CatalogAPITimeout  time.Duration
	RecommenderURL     string
	RecommenderTimeout time.Duration
	AuditorURL         string
	AuditorTimeout     time.Duration
	TranslatorURL      string
	TranslatorTimeout  time.Duration
	ChatbotURL         string
	ChatbotTimeout     time.Duration
}

// Load reads configuration from process environment variables.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup reads and validates configuration using a custom lookup function.
func LoadFromLookup(lookup func(string) (string, bool)) (Config, error) {
	port, err := PortFromLookup(lookup)
	if err != nil {
		return Config{}, err
	}

	rabbitURI := stringOrDefault(lookup, "RABBITMQ_URI", defaultRabbitMQURI)
	if err := validateAMQPURI(rabbitURI); err != nil {
		return Config{}, fmt.Errorf("invalid RABBITMQ_URI: %w", err)
	}

	rabbitTimeoutS, err := positiveIntOrDefault(lookup, "RABBITMQ_TIMEOUT_S", defaultRabbitMQTimeoutS)
	if err != nil {
		return Config{}, err
	}

	retryMaxBackoffS, err := positiveIntOrDefault(lookup, "RETRY_MAX_BACKOFF_S", defaultRetryMaxBackoffS)
	if err != nil {
		return Config{}, err
	}

	catalogURL, err := httpURLOrDefault(lookup, "CATALOG_API_URL", defaultCatalogAPIURL)
	if err != nil {
		return Config{}, fmt.Errorf("invalid CATALOG_API_URL: %w", err)
	}

	catalogTimeoutS, err := positiveIntOrDefault(lookup, "CATALOG_API_TIMEOUT_S", defaultCatalogAPITimeoutS)
	if err != nil {
		return Config{}, err
	}

	recommenderURL, err := httpURLOrDefault(lookup, "RECOMMENDER_URL", defaultRecommenderURL)
	if err != nil {
		return Config{}, fmt.Errorf("invalid RECOMMENDER_URL: %w", err)
	}

	recommenderTimeoutS, err := positiveIntOrDefault(lookup, "RECOMMENDER_TIMEOUT_S", defaultRecommenderTimeout)
	if err != nil {
		return Config{}, err
	}

	auditorURL, err := httpURLOrDefault(lookup, "AUDITOR_URL", defaultAuditorURL)
	if err != nil {
		return Config{}, fmt.Errorf("invalid AUDITOR_URL: %w", err)
	}

	auditorTimeoutS, err := positiveIntOrDefault(lookup, "AUDITOR_TIMEOUT_S", defaultAuditorTimeoutS)
	if err != nil {
		return Config{}, err
	}

	translatorURL, err := httpURLOrDefault(lookup, "TRANSLATOR_URL", defaultTranslatorURL)
	if err != nil {
		return Config{}, fmt.Errorf("invalid TRANSLATOR_URL: %w", err)
	}

	translatorTimeoutS, err := positiveIntOrDefault(lookup, "TRANSLATOR_TIMEOUT_S", defaultTranslatorTimeoutS)
	if err != nil {
		return Config{}, err
	}

	chatbotURL, err := httpURLOrDefault(lookup, "CHATBOT_URL", defaultChatbotURL)
	if err != nil {
		return Config{}, fmt.Errorf("invalid CHATBOT_URL: %w", err)
	}

	chatbotTimeoutS, err := positiveIntOrDefault(lookup, "CHATBOT_TIMEOUT_S", defaultChatbotTimeoutS)
	if err != nil {
		return Config{}, err
	}

	return Config{
		Port:               port,
		RabbitMQURI:        rabbitURI,
		RabbitMQTimeout:    time.Duration(rabbitTimeoutS) * time.Second,
		RetryMaxBackoff:    time.Duration(retryMaxBackoffS) * time.Second,
		CatalogAPIURL:      catalogURL,
		CatalogAPITimeout:  time.Duration(catalogTimeoutS) * time.Second,
		RecommenderURL:     recommenderURL,
		RecommenderTimeout: time.Duration(recommenderTimeoutS) * time.Second,
		AuditorURL:         auditorURL,
		AuditorTimeout:     time.Duration(auditorTimeoutS) * time.Second,
		TranslatorURL:      translatorURL,
		TranslatorTimeout:  time.Duration(translatorTimeoutS) * time.Second,
		ChatbotURL:         chatbotURL,
		ChatbotTimeout:     time.Duration(chatbotTimeoutS) * time.Second,
	}, nil
}

// PortFromEnv reads PORT from the process environment with default 8000.
func PortFromEnv() (int, error) {
	return PortFromLookup(os.LookupEnv)
}

// PortFromLookup reads and validates PORT using a custom lookup function.
func PortFromLookup(lookup func(string) (string, bool)) (int, error) {
	port, err := positiveIntOrDefault(lookup, "PORT", defaultPort)
	if err != nil {
		return 0, err
	}
	if port > 65535 {
		return 0, fmt.Errorf("invalid PORT %d: must be between 1 and 65535", port)
	}
	return port, nil
}

func stringOrDefault(lookup func(string) (string, bool), key, defaultValue string) string {
	rawValue, ok := lookup(key)
	if !ok {
		return defaultValue
	}
	trimmed := strings.TrimSpace(rawValue)
	if trimmed == "" {
		return defaultValue
	}
	return trimmed
}

func positiveIntOrDefault(lookup func(string) (string, bool), key string, defaultValue int) (int, error) {
	rawValue, ok := lookup(key)
	if !ok || strings.TrimSpace(rawValue) == "" {
		return defaultValue, nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(rawValue))
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be a positive integer", key, rawValue)
	}
	return parsed, nil
}

func validateAMQPURI(rawURI string) error {
	parsedURL, err := url.Parse(rawURI)
	if err != nil {
		return err
	}
	if parsedURL.Scheme != "amqp" && parsedURL.Scheme != "amqps" {
		return fmt.Errorf("unsupported scheme %q", parsedURL.Scheme)
	}
	if parsedURL.Host == "" {
		return fmt.Errorf("missing host")
	}
	return nil
}

func httpURLOrDefault(lookup func(string) (string, bool), key, defaultValue string) (string, error) {
	rawURL := stringOrDefault(lookup, key, defaultValue)
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return "", fmt.Errorf("unsupported scheme %q", parsedURL.Scheme)
	}
	if parsedURL.Host == "" {
		return "", fmt.Errorf("missing host")
	}
	return strings.TrimRight(rawURL, "/"), nil
}
