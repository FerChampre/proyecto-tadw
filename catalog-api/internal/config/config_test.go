package config

import (
	"testing"
	"time"
)

func mapLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, exists := values[key]
		return value, exists
	}
}

func TestLoadFromLookupDefaults(t *testing.T) {
	loadedConfig, err := LoadFromLookup(mapLookup(map[string]string{}))
	if err != nil {
		t.Fatalf("expected no error with defaults, got %v", err)
	}

	if loadedConfig.MongoURI != "mongodb://mongo:27017/peliculas-proyectos" {
		t.Fatalf("unexpected MongoURI: %s", loadedConfig.MongoURI)
	}
	if loadedConfig.MongoDatabase != "peliculas-proyectos" {
		t.Fatalf("unexpected MongoDatabase: %s", loadedConfig.MongoDatabase)
	}
	if loadedConfig.MongoTimeout != 10*time.Second {
		t.Fatalf("unexpected MongoTimeout: %v", loadedConfig.MongoTimeout)
	}
	if loadedConfig.RabbitMQURI != "amqp://app:app@rabbitmq:5672/" {
		t.Fatalf("unexpected RabbitMQURI: %s", loadedConfig.RabbitMQURI)
	}
	if loadedConfig.RabbitMQTimeout != 10*time.Second {
		t.Fatalf("unexpected RabbitMQTimeout: %v", loadedConfig.RabbitMQTimeout)
	}
	if loadedConfig.RetryMaxBackoff != 30*time.Second {
		t.Fatalf("unexpected RetryMaxBackoff: %v", loadedConfig.RetryMaxBackoff)
	}
	if loadedConfig.Port != 8000 {
		t.Fatalf("unexpected Port: %d", loadedConfig.Port)
	}
}

func TestLoadFromLookupOverridesAndDBExtraction(t *testing.T) {
	loadedConfig, err := LoadFromLookup(mapLookup(map[string]string{
		"MONGO_URI":           "mongodb://db1:27017/custom_db?replicaSet=rs0",
		"MONGO_TIMEOUT_S":     "25",
		"RABBITMQ_URI":        "amqps://user:pass@broker:5671/vhost",
		"RABBITMQ_TIMEOUT_S":  "15",
		"RETRY_MAX_BACKOFF_S": "45",
		"PORT":                "9090",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if loadedConfig.MongoDatabase != "custom_db" {
		t.Fatalf("expected custom_db, got %s", loadedConfig.MongoDatabase)
	}
	if loadedConfig.MongoTimeout != 25*time.Second {
		t.Fatalf("unexpected MongoTimeout: %v", loadedConfig.MongoTimeout)
	}
	if loadedConfig.RabbitMQTimeout != 15*time.Second {
		t.Fatalf("unexpected RabbitMQTimeout: %v", loadedConfig.RabbitMQTimeout)
	}
	if loadedConfig.RetryMaxBackoff != 45*time.Second {
		t.Fatalf("unexpected RetryMaxBackoff: %v", loadedConfig.RetryMaxBackoff)
	}
	if loadedConfig.Port != 9090 {
		t.Fatalf("expected Port 9090, got %d", loadedConfig.Port)
	}

	configWithoutPath, err := LoadFromLookup(mapLookup(map[string]string{
		"MONGO_URI": "mongodb://mongo:27017",
	}))
	if err != nil {
		t.Fatalf("unexpected error without path: %v", err)
	}
	if configWithoutPath.MongoDatabase != "peliculas-proyectos" {
		t.Fatalf("expected fallback db peliculas-proyectos, got %s", configWithoutPath.MongoDatabase)
	}
}

func TestLoadFromLookupValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{name: "zero_mongo_timeout", env: map[string]string{"MONGO_TIMEOUT_S": "0"}},
		{name: "negative_mongo_timeout", env: map[string]string{"MONGO_TIMEOUT_S": "-5"}},
		{name: "non_int_rabbitmq_timeout", env: map[string]string{"RABBITMQ_TIMEOUT_S": "abc"}},
		{name: "zero_retry_backoff", env: map[string]string{"RETRY_MAX_BACKOFF_S": "0"}},
		{name: "zero_port", env: map[string]string{"PORT": "0"}},
		{name: "port_over_65535", env: map[string]string{"PORT": "70000"}},
		{name: "invalid_mongo_scheme", env: map[string]string{"MONGO_URI": "http://mongo:27017"}},
		{name: "invalid_amqp_scheme", env: map[string]string{"RABBITMQ_URI": "http://rabbitmq:5672"}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := LoadFromLookup(mapLookup(testCase.env)); err == nil {
				t.Fatalf("expected error for %s, got nil", testCase.name)
			}
		})
	}
}
