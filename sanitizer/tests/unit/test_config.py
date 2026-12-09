"""Tests de `Config.from_env` (T02)."""

import pytest

from sanitizer.config import Config, ConfigError


def test_defaults_match_compose() -> None:
    cfg = Config.from_env({})
    assert cfg.mongo_uri == "mongodb://mongo:27017/peliculas-proyectos"
    assert cfg.mongo_timeout_s == 10.0
    assert cfg.rabbitmq_uri == "amqp://app:app@rabbitmq:5672/"
    assert cfg.rabbitmq_timeout_s == 10.0
    assert cfg.llm_adapter_url == "http://llm-adapter:8000"
    assert cfg.llm_adapter_timeout_s == 90.0
    assert cfg.retry_max_backoff_s == 30.0
    assert cfg.llm_batch_size == 20
    assert cfg.llm_adapter_retry_s == 5.0
    assert cfg.mongo_database == "peliculas-proyectos"


def test_reads_os_environ_when_env_is_none(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("LLM_BATCH_SIZE", "5")
    assert Config.from_env().llm_batch_size == 5


def test_overrides() -> None:
    cfg = Config.from_env(
        {"MONGO_TIMEOUT_S": "2.5", "MONGO_URI": "mongodb://x:1/otra", "LLM_ADAPTER_RETRY_S": "2"}
    )
    assert cfg.mongo_timeout_s == 2.5
    assert cfg.llm_adapter_retry_s == 2.0
    assert cfg.mongo_database == "otra"


@pytest.mark.parametrize(
    ("name", "value"),
    [
        ("MONGO_TIMEOUT_S", "abc"),
        ("MONGO_TIMEOUT_S", "0"),
        ("RABBITMQ_TIMEOUT_S", "-1"),
        ("LLM_ADAPTER_TIMEOUT_S", "nan"),
        ("RETRY_MAX_BACKOFF_S", "inf"),
        ("LLM_ADAPTER_RETRY_S", "0"),
        ("LLM_ADAPTER_RETRY_S", "x"),
        ("LLM_BATCH_SIZE", "0"),
        ("LLM_BATCH_SIZE", "2.5"),
        ("LLM_BATCH_SIZE", "x"),
        ("MONGO_URI", ""),
        ("RABBITMQ_URI", "  "),
        ("LLM_ADAPTER_URL", ""),
    ],
)
def test_invalid_value_raises_config_error_naming_variable(name: str, value: str) -> None:
    with pytest.raises(ConfigError, match=name):
        Config.from_env({name: value})


def test_batch_size_sin_tope_fijo() -> None:
    # El máximo lo fija la misma variable en llm-adapter (A8 de su spec), no el sanitizer.
    assert Config.from_env({"LLM_BATCH_SIZE": "1"}).llm_batch_size == 1
    assert Config.from_env({"LLM_BATCH_SIZE": "20"}).llm_batch_size == 20
    assert Config.from_env({"LLM_BATCH_SIZE": "200"}).llm_batch_size == 200


def test_mongo_uri_without_database_raises() -> None:
    cfg = Config.from_env({"MONGO_URI": "mongodb://mongo:27017"})
    with pytest.raises(ConfigError, match="MONGO_URI"):
        _ = cfg.mongo_database
