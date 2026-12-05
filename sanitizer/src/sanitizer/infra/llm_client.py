"""Cliente de `llm-adapter` (plan §5.6, contrato 05 §5)."""

import logging
import time
from collections.abc import Callable, Sequence
from typing import Any

import httpx

from sanitizer.config import Config
from sanitizer.retry import retry_forever

log = logging.getLogger(__name__)

PATH = "/v1/rating-inference"


class LlmAdapterError(Exception):
    """Respuesta del adaptador que no se arregla reintentando (es un bug)."""


class _Unavailable(Exception):
    """El adaptador respondió 503: se reintenta."""


def _is_transient(exc: BaseException) -> bool:
    # `TransportError` incluye los timeouts y los errores de red.
    return isinstance(exc, httpx.TransportError | _Unavailable)


class LlmClient:
    def __init__(self, config: Config, *, sleep: Callable[[float], None] = time.sleep) -> None:
        self._max_backoff_s = config.retry_max_backoff_s
        self._sleep = sleep
        self._http = httpx.Client(
            base_url=config.llm_adapter_url, timeout=config.llm_adapter_timeout_s
        )

    def infer(self, items: Sequence[tuple[str, str]]) -> list[dict[str, Any]]:
        """Pide la nota de cada `(id_hex, texto)`; devuelve los ítems de la respuesta sin validar.

        Reintenta sin límite ante timeout, error de red o 503. Otro status lanza
        `LlmAdapterError`.
        """
        body = {"items": [{"id": id_, "text": text} for id_, text in items]}
        return retry_forever(
            lambda: self._post(body),
            is_transient=_is_transient,
            what="llm-adapter",
            max_backoff_s=self._max_backoff_s,
            sleep=self._sleep,
        )

    def _post(self, body: dict[str, Any]) -> list[dict[str, Any]]:
        response = self._http.post(PATH, json=body)
        if response.status_code == 503:
            raise _Unavailable("llm-adapter respondió 503")
        if response.status_code != 200:
            raise LlmAdapterError(
                f"llm-adapter respondió {response.status_code}: {response.text[:200]}"
            )
        try:
            payload = response.json()
        except ValueError:
            raise LlmAdapterError(
                "llm-adapter respondió 200 con un cuerpo que no es JSON"
            ) from None
        result = payload.get("items") if isinstance(payload, dict) else None
        if not isinstance(result, list):
            raise LlmAdapterError("llm-adapter respondió 200 sin una lista `items`")
        return result

    def close(self) -> None:
        self._http.close()
