"""Configuración desde variables de entorno (plan §5.10)."""

import math
import os
from collections.abc import Mapping
from dataclasses import dataclass

from pymongo.errors import InvalidURI
from pymongo.uri_parser import parse_uri


class ConfigError(Exception):
    """Variable de entorno inválida; el mensaje nombra la variable."""


def _text(env: Mapping[str, str], name: str, default: str) -> str:
    value = env.get(name, default)
    if not value.strip():
        raise ConfigError(f"{name}: no puede estar vacía")
    return value.strip()


def _positive_float(env: Mapping[str, str], name: str, default: str) -> float:
    raw = env.get(name, default)
    try:
        value = float(raw)
    except ValueError:
        raise ConfigError(f"{name}: no es un número ({raw!r})") from None
    if not math.isfinite(value) or value <= 0:
        raise ConfigError(f"{name}: debe ser un número finito mayor que 0 ({raw!r})")
    return value


def _batch_size(env: Mapping[str, str], name: str, default: str) -> int:
    raw = env.get(name, default)
    try:
        value = int(raw)
    except ValueError:
        raise ConfigError(f"{name}: no es un entero ({raw!r})") from None
    # Sin tope fijo: el máximo lo fija la misma variable en llm-adapter.
    if value < 1:
        raise ConfigError(f"{name}: debe ser un entero mayor o igual que 1 ({raw!r})")
    return value


@dataclass(frozen=True)
class Config:
    mongo_uri: str
    mongo_timeout_s: float
    rabbitmq_uri: str
    rabbitmq_timeout_s: float
    llm_adapter_url: str
    llm_adapter_timeout_s: float
    retry_max_backoff_s: float
    llm_batch_size: int
    # Espera fija entre reintentos cuando llm-adapter responde 503 (igual a su Retry-After).
    llm_adapter_retry_s: float = 5.0

    @classmethod
    def from_env(cls, env: Mapping[str, str] | None = None) -> "Config":
        """Lee y valida la configuración; usa `os.environ` si `env` es `None`."""
        e = os.environ if env is None else env
        return cls(
            mongo_uri=_text(e, "MONGO_URI", "mongodb://mongo:27017/peliculas-proyectos"),
            mongo_timeout_s=_positive_float(e, "MONGO_TIMEOUT_S", "10"),
            rabbitmq_uri=_text(e, "RABBITMQ_URI", "amqp://app:app@rabbitmq:5672/"),
            rabbitmq_timeout_s=_positive_float(e, "RABBITMQ_TIMEOUT_S", "10"),
            llm_adapter_url=_text(e, "LLM_ADAPTER_URL", "http://llm-adapter:8000"),
            llm_adapter_timeout_s=_positive_float(e, "LLM_ADAPTER_TIMEOUT_S", "90"),
            retry_max_backoff_s=_positive_float(e, "RETRY_MAX_BACKOFF_S", "30"),
            llm_batch_size=_batch_size(e, "LLM_BATCH_SIZE", "20"),
            llm_adapter_retry_s=_positive_float(e, "LLM_ADAPTER_RETRY_S", "5"),
        )

    @property
    def mongo_database(self) -> str:
        """Nombre de la base, tomado del `MONGO_URI`."""
        try:
            database = parse_uri(self.mongo_uri)["database"]
        except InvalidURI as exc:
            raise ConfigError(f"MONGO_URI: URI inválida ({exc})") from None
        if not database:
            raise ConfigError("MONGO_URI: el URI no indica la base de datos")
        return database
