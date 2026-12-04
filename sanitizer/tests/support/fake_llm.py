"""`llm-adapter` falso sobre `pytest-httpserver` (contrato: docs/contratos/05-apis.md §5).

Responde `POST /v1/rating-inference`. Sin programar nada, cada reseña recibe una nota
determinista derivada de su `id` (`default_rating`) y una justificación fija. Se puede
programar el comportamiento por reseña y de forma global; ver `FakeLLM`.
"""

import hashlib
import json
import threading
from typing import Any

from pytest_httpserver import HTTPServer
from werkzeug import Request, Response

PATH = "/v1/rating-inference"
DEFAULT_JUSTIFICATION = "Justificación fija del llm-adapter falso."

_UNSET = object()


def default_rating(review_id: str) -> int:
    """Nota 1-5 determinista a partir del `id` (hash estable entre corridas)."""
    digest = hashlib.sha256(review_id.encode()).digest()
    return int.from_bytes(digest[:4], "big") % 5 + 1


def _error_response(status: int, code: str, message: str) -> Response:
    """Cuerpo de error con el formato de 03 §4.1."""
    body = {"error": {"code": code, "message": message, "details": {}}}
    headers = {"Retry-After": "1"} if status == 503 else {}
    return Response(
        json.dumps(body), status=status, content_type="application/json", headers=headers
    )


class FakeLLM:
    """Falso programable. Los pedidos recibidos quedan en `requests` (cuerpos JSON)."""

    def __init__(self, httpserver: HTTPServer) -> None:
        self._server = httpserver
        self._lock = threading.Lock()
        self._release = threading.Event()  # corta las demoras al terminar el test
        self.requests: list[dict[str, Any]] = []
        self.reset()
        httpserver.expect_request(PATH, method="POST").respond_with_handler(self._handle)

    # --- Programación -----------------------------------------------------

    def reset(self) -> None:
        """Vuelve al comportamiento por defecto y borra los pedidos guardados."""
        with self._lock:
            self.requests.clear()
            self._per_review: dict[str, dict[str, Any] | None] = {}
            self._fail_503_calls = 0
            self._delay_s = 0.0
            self._delay_calls: int | None = None
            self._status: tuple[int, dict[str, Any] | None] | None = None

    def set_rating(
        self, review_id: str, rating: int, justification: str = DEFAULT_JUSTIFICATION
    ) -> None:
        """Nota válida con justificación."""
        self.set_item(review_id, rating=rating, justification=justification, error=None)

    def set_invalid_output(self, review_id: str) -> None:
        """`error: "invalid_output"` con `rating` y `justification` en `null`."""
        self.set_item(review_id, rating=None, justification=None, error="invalid_output")

    def set_omitted(self, review_id: str) -> None:
        """La reseña no aparece en la respuesta."""
        with self._lock:
            self._per_review[review_id] = None

    def set_item(self, review_id: str, **fields: Any) -> None:
        """Ítem arbitrario; el `id` se agrega solo. Para campos que faltan, no pasarlos.

        Ejemplos: `set_item(i, rating=7, justification="x", error=None)` o
        `set_item(i, rating=3, error=None)` (sin `justification`).
        """
        with self._lock:
            self._per_review[review_id] = {"id": review_id, **fields}

    def fail_with_503(self, calls: int) -> None:
        """Responde `503 dependency_unavailable` en las primeras `calls` llamadas."""
        with self._lock:
            self._fail_503_calls = calls

    def delay(self, seconds: float, calls: int | None = None) -> None:
        """Demora `seconds` antes de responder, en las primeras `calls` llamadas (o en todas)."""
        with self._lock:
            self._delay_s = seconds
            self._delay_calls = calls

    def respond_status(self, status: int, code: str = "invalid_request") -> None:
        """Responde siempre con este status (error con el formato de 03 §4.1)."""
        with self._lock:
            self._status = (status, {"code": code})

    # --- Consulta ---------------------------------------------------------

    @property
    def url(self) -> str:
        """URL base, para `LLM_ADAPTER_URL`."""
        return self._server.url_for("").rstrip("/")

    @property
    def call_count(self) -> int:
        return len(self.requests)

    @property
    def requested_ids(self) -> list[str]:
        """`id` de todas las reseñas pedidas, en orden, de todas las llamadas."""
        return [item["id"] for body in self.requests for item in body.get("items", [])]

    def release(self) -> None:
        """Despierta las demoras en curso (el fixture lo llama al terminar)."""
        self._release.set()

    # --- Handler ----------------------------------------------------------

    def _handle(self, request: Request) -> Response:
        body = json.loads(request.get_data() or b"{}")
        with self._lock:
            self.requests.append(body)
            call_number = len(self.requests)
            delay_s, delay_calls = self._delay_s, self._delay_calls
            fail_503, status = self._fail_503_calls, self._status

        if delay_s and (delay_calls is None or call_number <= delay_calls):
            self._release.wait(delay_s)
        if status is not None:
            return _error_response(status[0], status[1]["code"], "Error programado.")
        if call_number <= fail_503:
            return _error_response(503, "dependency_unavailable", "Servicio no disponible.")

        items: list[dict[str, Any]] = []
        for requested in body.get("items", []):
            review_id = requested["id"]
            with self._lock:
                programmed = self._per_review.get(review_id, _UNSET)
            if programmed is None:
                continue
            if programmed is _UNSET:
                programmed = {
                    "id": review_id,
                    "rating": default_rating(review_id),
                    "justification": DEFAULT_JUSTIFICATION,
                    "error": None,
                }
            items.append(programmed)
        return Response(json.dumps({"items": items}), content_type="application/json")


__all__ = ["DEFAULT_JUSTIFICATION", "FakeLLM", "default_rating"]
