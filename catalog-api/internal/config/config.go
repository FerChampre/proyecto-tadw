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
	defaultMongoURI         = "mongodb://mongo:27017/peliculas-proyectos"
	defaultMongoDatabase    = "peliculas-proyectos"
	defaultMongoTimeoutS    = 10
	defaultRabbitMQURI      = "amqp://app:app@rabbitmq:5672/"
	defaultRabbitMQTimeoutS = 10
	defaultRetryMaxBackoffS = 30
	defaultPort             = 8000
)

// Config holds runtime settings loaded from environment variables.
type Config struct {
	MongoURI        string
	MongoDatabase   string
	MongoTimeout    time.Duration
	RabbitMQURI     string
	RabbitMQTimeout time.Duration
	RetryMaxBackoff time.Duration
	Port            int
}

// Load reads configuration from process environment variables.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup reads and validates configuration using a custom lookup function.
func LoadFromLookup(lookup func(string) (string, bool)) (Config, error) {
	mongoURI := stringOrDefault(lookup, "MONGO_URI", defaultMongoURI)
	databaseName, err := extractMongoDatabase(mongoURI)
	if err != nil {
		return Config{}, fmt.Errorf("invalid MONGO_URI: %w", err)
	}

	mongoTimeoutS, err := positiveIntOrDefault(lookup, "MONGO_TIMEOUT_S", defaultMongoTimeoutS)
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

	port, err := PortFromLookup(lookup)
	if err != nil {
		return Config{}, err
	}

	return Config{
		MongoURI:        mongoURI,
		MongoDatabase:   databaseName,
		MongoTimeout:    time.Duration(mongoTimeoutS) * time.Second,
		RabbitMQURI:     rabbitURI,
		RabbitMQTimeout: time.Duration(rabbitTimeoutS) * time.Second,
		RetryMaxBackoff: time.Duration(retryMaxBackoffS) * time.Second,
		Port:            port,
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

func extractMongoDatabase(rawURI string) (string, error) {
	parsedURL, err := url.Parse(rawURI)
	if err != nil {
		return "", err
	}
	if parsedURL.Scheme != "mongodb" && parsedURL.Scheme != "mongodb+srv" {
		return "", fmt.Errorf("unsupported scheme %q", parsedURL.Scheme)
	}
	if parsedURL.Host == "" {
		return "", fmt.Errorf("missing host")
	}
	databaseName := strings.TrimPrefix(parsedURL.Path, "/")
	if slashIndex := strings.Index(databaseName, "/"); slashIndex >= 0 {
		databaseName = databaseName[:slashIndex]
	}
	if databaseName == "" {
		return defaultMongoDatabase, nil
	}
	return databaseName, nil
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
