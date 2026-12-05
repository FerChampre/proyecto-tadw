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

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFromLookup(mapLookup(map[string]string{}))
	if err != nil {
		t.Fatalf("expected no error with defaults, got %v", err)
	}
	if cfg.MongoURI != "mongodb://mongo:27017/peliculas-proyectos" {
		t.Fatalf("unexpected MongoURI: %s", cfg.MongoURI)
	}
	if cfg.MongoDatabase != "peliculas-proyectos" {
		t.Fatalf("unexpected MongoDatabase: %s", cfg.MongoDatabase)
	}
	if cfg.MongoTimeout != 10*time.Second {
		t.Fatalf("unexpected MongoTimeout: %v", cfg.MongoTimeout)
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
	if cfg.Port != 8000 {
		t.Fatalf("unexpected Port: %d", cfg.Port)
	}
}

func TestLoadOverridesAndFallbackDB(t *testing.T) {
	cfg, err := LoadFromLookup(mapLookup(map[string]string{
		"MONGO_URI":           "mongodb://localhost:27017",
		"MONGO_TIMEOUT_S":     "15",
		"RABBITMQ_URI":        "amqps://user:pass@broker:5671/vhost",
		"RABBITMQ_TIMEOUT_S":  "20",
		"RETRY_MAX_BACKOFF_S": "45",
		"PORT":                "9090",
	}))
	if err != nil {
		t.Fatalf("expected valid override config, got %v", err)
	}
	if cfg.MongoDatabase != "peliculas-proyectos" {
		t.Fatalf("expected fallback db peliculas-proyectos, got %s", cfg.MongoDatabase)
	}
	if cfg.MongoTimeout != 15*time.Second || cfg.RabbitMQTimeout != 20*time.Second || cfg.RetryMaxBackoff != 45*time.Second {
		t.Fatalf("unexpected durations: %+v", cfg)
	}
	if cfg.Port != 9090 {
		t.Fatalf("expected port 9090, got %d", cfg.Port)
	}
}

func TestLoadInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"bad mongo scheme", map[string]string{"MONGO_URI": "http://mongo:27017"}},
		{"missing mongo host", map[string]string{"MONGO_URI": "mongodb:///peliculas-proyectos"}},
		{"bad rabbit scheme", map[string]string{"RABBITMQ_URI": "http://rabbitmq:5672/"}},
		{"missing rabbit host", map[string]string{"RABBITMQ_URI": "amqp:///"}},
		{"zero mongo timeout", map[string]string{"MONGO_TIMEOUT_S": "0"}},
		{"negative rabbit timeout", map[string]string{"RABBITMQ_TIMEOUT_S": "-3"}},
		{"non numeric backoff", map[string]string{"RETRY_MAX_BACKOFF_S": "abc"}},
		{"port zero", map[string]string{"PORT": "0"}},
		{"port too high", map[string]string{"PORT": "65536"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadFromLookup(mapLookup(tc.env)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
